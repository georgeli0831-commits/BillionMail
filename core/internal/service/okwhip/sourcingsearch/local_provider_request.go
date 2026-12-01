package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"bytes"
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

var newLocalSearchClient = func() (*http.Client, error) {
	client, err := brokerhttp.Client("search", 15*time.Second)
	if err == nil {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client, err
}

var companyDomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

const braveLocalPreviewMax = 20

func localPreviewResultLimit(provider string) int {
	if provider == "brave" {
		return braveLocalPreviewMax
	}
	return 10
}

func hunterDomain(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) > 253 || !companyDomainPattern.MatchString(value) || net.ParseIP(value) != nil || strings.HasSuffix(value, ".local") || strings.HasSuffix(value, ".internal") || strings.HasSuffix(value, ".localhost") {
		return "", errors.New("Hunter需要明确的公司域名，不支持URL、IP或邮箱猜测")
	}
	return value, nil
}

func validateLocalQuery(input LocalProviderQuery) error {
	if input.Count < 1 || input.Count > localPreviewResultLimit(input.Provider) || (input.Country != "" && !countryFormat.MatchString(input.Country)) || (input.SearchLang != "" && !searchLanguageFormat.MatchString(input.SearchLang)) {
		return errLocalConfig
	}
	if input.ContactChannel != "" && input.ContactChannel != "any" && input.ContactChannel != "email" && input.ContactChannel != "whatsapp" {
		return errLocalConfig
	}
	if input.Provider == "hunter" {
		_, err := hunterDomain(input.Domain)
		return err
	}
	returnValue := validBraveQuery(BraveQuery{Query: input.Query, Count: input.Count, Country: input.Country, SearchLang: input.SearchLang})
	if !returnValue {
		return errLocalConfig
	}
	return nil
}

func providerRequest(ctx context.Context, input LocalProviderQuery, key string) (*http.Request, error) {
	query, err := contactIntent(input.Query, input.ContactChannel)
	if err != nil {
		return nil, err
	}
	method, endpoint, header := http.MethodPost, "", "X-API-KEY"
	payload := map[string]any{}
	switch input.Provider {
	case "serper":
		endpoint = "https://google.serper.dev/search"
		payload = map[string]any{"q": query, "num": input.Count}
		if input.Country != "" {
			payload["gl"] = strings.ToLower(input.Country)
		}
		if input.SearchLang != "" {
			payload["hl"] = input.SearchLang
		}
	case "tavily":
		endpoint = "https://api.tavily.com/search"
		header = "Authorization"
		payload = map[string]any{"query": query, "max_results": input.Count, "search_depth": "basic", "topic": "general", "auto_parameters": false, "include_answer": false, "include_raw_content": false, "include_images": false}
	case "exa":
		endpoint = "https://api.exa.ai/search"
		payload = map[string]any{"query": query, "type": "auto", "numResults": input.Count, "contents": map[string]any{"highlights": true}}
	case "hunter":
		domain, e := hunterDomain(input.Domain)
		if e != nil {
			return nil, e
		}
		endpoint = "https://api.hunter.io/v2/domain-search?" + url.Values{"domain": {domain}, "limit": {strconv.Itoa(input.Count)}, "provenance": {"found"}}.Encode()
		method = http.MethodGet
		header = "Authorization"
	default:
		return nil, errLocalConfig
	}
	var body io.Reader
	if method == http.MethodPost {
		raw, e := json.Marshal(payload)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if header == "Authorization" {
		key = "Bearer " + key
	}
	req.Header.Set(header, key)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func callLocalProvider(ctx context.Context, input LocalProviderQuery, key string) ([]LocalSearchResult, error) {
	req, err := providerRequest(ctx, input, key)
	if err != nil {
		return nil, err
	}
	client, err := newLocalSearchClient()
	if err != nil {
		return nil, errors.New("搜索连接代理不可用")
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("搜索供应商连接失败；不会自动重试")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("搜索供应商拒绝请求，请核对API Key、额度和套餐；不会自动重试")
	}
	media, _, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaErr != nil || media != "application/json" {
		return nil, errors.New("搜索响应格式无效")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || !utf8.Valid(raw) {
		return nil, errors.New("搜索响应超过限制或无效")
	}
	return parseLocalProvider(input, raw)
}
