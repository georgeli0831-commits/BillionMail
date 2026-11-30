package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrProviderUnavailable = errors.New("search provider request failed")
var ErrProviderRateLimited = errors.New("search provider rate limited; no automatic retry")
var countryFormat = regexp.MustCompile(`^[A-Z]{2}$`)
var searchLanguageFormat = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z]{2,4})?$`)
var uiLanguageFormat = regexp.MustCompile(`^[a-z]{2,3}-[A-Z]{2}$`)

func NewBraveClient(config BraveConfig, client *http.Client) *BraveClient {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 5 * time.Second, MaxConnsPerHost: 2}}
		transport, err := brokerhttp.Transport("search", client.Transport)
		if err != nil {
			transport = unavailableSearchTransport{}
		}
		client.Transport = transport
	}
	copy := *client
	copy.Jar = nil
	copy.Timeout = 7 * time.Second
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &BraveClient{config: config, client: &copy, endpoint: "https://api.search.brave.com/res/v1/web/search"}
}

type unavailableSearchTransport struct{}

func (unavailableSearchTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, ErrProviderUnavailable
}

func validBraveQuery(input BraveQuery) bool {
	if !utf8.ValidString(input.Query) || strings.TrimSpace(input.Query) == "" || utf8.RuneCountInString(input.Query) > 600 || len(strings.Fields(input.Query)) > 75 || strings.ContainsAny(input.Query, "\x00\r\n") || input.Count < 1 || input.Count > 20 || input.Offset < 0 || input.Offset > 9 {
		return false
	}
	if input.Country != "" && !countryFormat.MatchString(input.Country) || input.SearchLang != "" && !searchLanguageFormat.MatchString(input.SearchLang) || input.UILang != "" && !uiLanguageFormat.MatchString(input.UILang) {
		return false
	}
	if input.Freshness == "" || input.Freshness == "pd" || input.Freshness == "pw" || input.Freshness == "pm" || input.Freshness == "py" {
		return true
	}
	parts := strings.Split(input.Freshness, "to")
	if len(parts) != 2 {
		return false
	}
	from, err := time.Parse("2006-01-02", parts[0])
	if err != nil {
		return false
	}
	to, err := time.Parse("2006-01-02", parts[1])
	return err == nil && !from.After(to)
}

func cleanResultURL(value string) (string, bool) {
	if len(value) > 2048 || strings.ContainsAny(value, "\\\r\n\t") {
		return "", false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Opaque != "" || parsed.Port() != "" && parsed.Port() != "443" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	host, err = suppression.Normalize("domain", host)
	if err != nil || net.ParseIP(host) != nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", false
	}
	last := host[strings.LastIndexByte(host, '.')+1:]
	if _, err := strconv.ParseUint(last, 10, 64); err == nil {
		return "", false
	}
	parsed.Host = host
	parsed.Fragment = ""
	return parsed.String(), true
}

// Search performs exactly one request and returns ephemeral discovery metadata.
// Storage rights are a prerequisite even for this adapter; it never writes to a
// database or log. A success does not prove any result company meets filters.
func (b *BraveClient) Search(ctx context.Context, input BraveQuery) (BravePage, error) {
	return b.search(ctx, input, true)
}

func (b *BraveClient) search(ctx context.Context, input BraveQuery, requireStorage bool) (BravePage, error) {
	page := BravePage{Results: []BraveResult{}}
	status := b.Status()
	if !status.Configured {
		return page, ErrNotConfigured
	}
	if requireStorage && !status.StorageRightsConfirmed {
		return page, ErrStorageRightsRequired
	}
	if err := ValidateConfig(); err != nil {
		return page, err
	}
	if !validBraveQuery(input) || len(b.config.APIKey) > 4096 || strings.ContainsAny(b.config.APIKey, "\r\n") {
		return page, &sourcing.ValidationError{Message: "invalid bounded search query"}
	}
	parameters := url.Values{"q": {input.Query}, "count": {strconv.Itoa(input.Count)}, "offset": {strconv.Itoa(input.Offset)}, "result_filter": {"web"}, "text_decorations": {"false"}, "spellcheck": {"false"}, "safesearch": {"strict"}}
	for _, item := range []struct{ key, value string }{{"country", input.Country}, {"search_lang", input.SearchLang}, {"ui_lang", input.UILang}, {"freshness", input.Freshness}} {
		if item.value != "" {
			parameters.Set(item.key, item.value)
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, b.endpoint+"?"+parameters.Encode(), nil)
	if err != nil {
		return page, ErrProviderUnavailable
	}
	request.Header.Set("X-Subscription-Token", b.config.APIKey)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "BillionMail-Okwhip-Research/1.0")
	if err := ctx.Err(); err != nil {
		return page, err
	}
	// Reserve the attempt before I/O: a timeout cannot establish that the
	// provider did not receive or charge for the request.
	page.RequestsUsed = 1
	response, err := b.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return page, ctx.Err()
		}
		return page, ErrProviderUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return page, ErrProviderRateLimited
	}
	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || err != nil || media != "application/json" {
		return page, ErrProviderUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	if err != nil || len(body) > 1024*1024 || !utf8.Valid(body) {
		return page, ErrProviderUnavailable
	}
	var decoded struct {
		Query struct {
			More    bool   `json:"more_results_available"`
			Altered string `json:"altered"`
		} `json:"query"`
		Web struct {
			Results []BraveResult `json:"results"`
		} `json:"web"`
	}
	if json.Unmarshal(body, &decoded) != nil || len(decoded.Web.Results) > 100 {
		return page, ErrProviderUnavailable
	}
	page.MoreResultsAvailable, page.QueryAltered = decoded.Query.More, decoded.Query.Altered != ""
	seen := map[string]bool{}
	for _, result := range decoded.Web.Results {
		link, valid := cleanResultURL(result.URL)
		if !valid || seen[link] || len(page.Results) >= input.Count {
			page.SkippedResults++
			continue
		}
		seen[link] = true
		page.Results = append(page.Results, BraveResult{URL: link, Title: clip(result.Title, 200), Description: clip(result.Description, 500)})
	}
	if decoded.Query.More && input.Offset < 9 {
		next := input.Offset + 1
		page.NextOffset = &next
	}
	return page, nil
}
