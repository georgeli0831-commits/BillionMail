package sourcingsearch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type localSearchTrip func(*http.Request) (*http.Response, error)

func (f localSearchTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubLocalProvider(t *testing.T, trip localSearchTrip) {
	t.Helper()
	previous := newLocalSearchClient
	newLocalSearchClient = func() (*http.Client, error) {
		return &http.Client{Transport: trip, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
	}
	t.Cleanup(func() { newLocalSearchClient = previous })
}

func localProviderResponse(status int, raw string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}
}

func TestLocalProvidersFourProtocolsSingleExplicitCallAndProvenance(t *testing.T) {
	localProviderFixture(t)
	calls := 0
	stubLocalProvider(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("preview deadline missing")
		}
		if strings.Contains(r.URL.RawQuery, "key") || r.Header.Get("X-Subscription-Token") != "" {
			t.Fatal("key URL or cross-provider auth")
		}
		if r.URL.Host == "api.hunter.io" {
			if r.Method != "GET" || r.URL.Path != "/v2/domain-search" || r.URL.Query().Get("domain") != "example.org" || r.URL.Query().Get("limit") != "2" || r.URL.Query().Get("provenance") != "found" || r.Header.Get("Authorization") != "Bearer synthetic-hunter" {
				t.Fatal("Hunter protocol mismatch")
			}
			return localProviderResponse(200, `{"data":{"domain":"example.org","organization":"Synthetic Foodservice","emails":[{"value":"found@example.org","provenance":"found","sources":[{"uri":"https://example.org/about"}],"verification":{"status":"valid"}},{"value":"guess@example.org","provenance":"inferred","sources":[{"uri":"https://example.org/old"}]},{"value":"other@other.org","provenance":"found","sources":[{"uri":"https://example.org/about"}]}]}}`), nil
		}
		if r.Method != "POST" || r.URL.Path != "/search" {
			t.Fatal("search endpoint/method")
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		switch r.URL.Host {
		case "google.serper.dev":
			if r.Header.Get("X-API-KEY") != "synthetic-serper" || payload["num"] != float64(2) || payload["gl"] != "us" || payload["hl"] != "en" || !strings.Contains(payload["q"].(string), "email contact") {
				t.Fatal("Serper protocol")
			}
			return localProviderResponse(200, `{"organic":[{"link":"https://example.org","title":"Synthetic Foodservice","snippet":"Contact found@example.org"}]}`), nil
		case "api.tavily.com":
			if r.Header.Get("Authorization") != "Bearer synthetic-tavily" || payload["max_results"] != float64(2) || payload["search_depth"] != "basic" || payload["auto_parameters"] != false || payload["include_answer"] != false || payload["include_images"] != false || payload["include_raw_content"] != false || payload["country"] != nil || payload["language"] != nil {
				t.Fatal("Tavily bounds")
			}
			return localProviderResponse(200, `{"results":[{"url":"https://example.org","title":"Synthetic Foodservice","content":"Contact found@example.org"}]}`), nil
		case "api.exa.ai":
			contents := payload["contents"].(map[string]any)
			if r.Header.Get("X-API-KEY") != "synthetic-exa" || payload["type"] != "auto" || payload["numResults"] != float64(2) || contents["highlights"] != true || contents["text"] != nil {
				t.Fatal("Exa bounds")
			}
			return localProviderResponse(200, `{"results":[{"url":"https://example.org","title":"Synthetic Foodservice","highlights":["Contact found@example.org"]}]}`), nil
		}
		t.Fatal("unexpected provider, fallback or enrichment")
		return nil, nil
	})
	for index, provider := range []string{"serper", "tavily", "exa", "hunter"} {
		if _, err := SetLocalSearchConfig(true, "synthetic-"+provider, provider); err != nil {
			t.Fatal(err)
		}
		if calls != index {
			t.Fatal("save called network")
		}
		page, err := PreviewLocalProvider(context.Background(), LocalProviderQuery{Provider: provider, Query: "cream distributors", Domain: "example.org", Count: 2, Country: "US", SearchLang: "en", ContactChannel: "email"})
		if err != nil || calls != index+1 || page.RequestsUsed != 1 || !page.Ephemeral || len(page.Results) != 1 || len(page.Results[0].Contacts) != 1 || page.Provider != provider {
			t.Fatal(provider, page, err)
		}
		contact := page.Results[0].Contacts[0]
		if contact.Value != "found@example.org" || len(contact.Sources) != 1 {
			t.Fatal("found contact/source missing")
		}
		if provider == "hunter" && (contact.Status != "provider_reported" || contact.ProviderStatus != "valid") {
			t.Fatal("Hunter status misrepresented")
		}
		if provider != "serper" && len(page.UnsupportedFilters) < 3 {
			t.Fatal("unsupported filters hidden")
		}
	}
}

func TestLocalProvidersNoFallbackRetryErrorEchoOrUnboundedSearch(t *testing.T) {
	localProviderFixture(t)
	if _, err := SetLocalSearchConfig(true, "synthetic-private-serper", "serper"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	status, body := 401, `{"error":"synthetic-private-serper"}`
	stubLocalProvider(t, func(*http.Request) (*http.Response, error) { calls++; return localProviderResponse(status, body), nil })
	query := LocalProviderQuery{Provider: "serper", Query: "synthetic", Count: 1}
	for _, fixture := range []struct {
		code int
		body string
	}{{401, body}, {200, `{"error":"bad"}`}, {200, strings.Repeat("x", (1<<20)+1)}} {
		status, body = fixture.code, fixture.body
		before := calls
		if _, err := PreviewLocalProvider(context.Background(), query); err == nil || strings.Contains(err.Error(), "synthetic-private-serper") || calls != before+1 {
			t.Fatal("error/retry behavior", err, calls)
		}
	}
	for _, invalid := range []LocalProviderQuery{{Provider: "hunter", Domain: "127.0.0.1", Count: 1}, {Provider: "hunter", Count: 1}, {Provider: "serper", Query: "x", Count: 11}, {Provider: "other", Query: "x", Count: 1}, {Provider: "serper", Query: "x", Count: 1, ContactChannel: "guess"}} {
		before := calls
		if _, err := PreviewLocalProvider(context.Background(), invalid); err == nil || calls != before {
			t.Fatal("invalid input network", invalid, err)
		}
	}
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	before := calls
	if _, err := PreviewLocalProvider(context.Background(), query); err == nil || calls != before {
		t.Fatal("nonlocal network")
	}
}

func TestLocalProvidersFoundOnlyEmptyDomainAndSecretEcho(t *testing.T) {
	localProviderFixture(t)
	SetLocalSearchConfig(true, `synthetic-quote-"-private`, "hunter")
	response := `{"data":{"domain":null,"organization":null,"emails":[]}}`
	stubLocalProvider(t, func(*http.Request) (*http.Response, error) { return localProviderResponse(200, response), nil })
	query := LocalProviderQuery{Provider: "hunter", Domain: "example.org", Count: 2}
	page, err := PreviewLocalProvider(context.Background(), query)
	if err != nil || len(page.Results) != 0 {
		t.Fatal("legitimate empty Hunter result", page, err)
	}
	response = `{"data":{"domain":"example.org","organization":"synthetic-quote-\"-private","emails":[{"value":"found@example.org","provenance":"found","sources":[{"uri":"http://example.org/about"}]}]}}`
	if _, err = PreviewLocalProvider(context.Background(), query); err == nil || strings.Contains(err.Error(), "synthetic-quote") {
		t.Fatal("escaped key echo accepted", err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	if _, err = PreviewLocalProvider(context.Background(), query); err != ErrDisabled {
		t.Fatal("search flag bypass", err)
	}
}

func TestLocalProvidersWhatsAppIntentNeverClaimsVerifiedAccount(t *testing.T) {
	localProviderFixture(t)
	SetLocalSearchConfig(true, "synthetic-exa", "exa")
	stubLocalProvider(t, func(r *http.Request) (*http.Response, error) {
		var payload map[string]any
		json.NewDecoder(r.Body).Decode(&payload)
		if !strings.Contains(payload["query"].(string), "WhatsApp wa.me") {
			t.Fatal("intent missing")
		}
		return localProviderResponse(200, `{"results":[{"url":"https://example.org","title":"WhatsApp support","highlights":["No public account link"]},{"url":"https://example.org/contact","title":"Synthetic public WhatsApp link","highlights":["https://wa.me/12025550100?text=Synthetic%20message"]}]}`), nil
	})
	page, err := PreviewLocalProvider(context.Background(), LocalProviderQuery{Provider: "exa", Query: "synthetic", Count: 2, ContactChannel: "whatsapp"})
	if err != nil || len(page.Results) != 2 || len(page.Results[0].Contacts) != 0 || len(page.Results[1].Contacts) != 1 || page.Results[1].Contacts[0].Status != "unverified_search_result" {
		t.Fatal(page, err)
	}
	if page.Results[1].Contacts[0].Value != "https://wa.me/12025550100" || page.Results[1].Contacts[0].Sources[0] != "https://example.org/contact" {
		t.Fatal("WA canonical/source mismatch")
	}
}
