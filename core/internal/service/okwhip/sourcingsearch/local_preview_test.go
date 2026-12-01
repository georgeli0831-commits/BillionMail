package sourcingsearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestLocalPreviewEphemeralSingleRequestWithoutStorageRights(t *testing.T) {
	enabledSearch(t)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("country") != "US" || r.URL.Query().Get("count") != "5" {
			t.Error("parameters lost")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"web":{"results":[{"url":"https://food.example.org","title":"Foodservice bakery supplies"},{"url":"https://smoke.example.org","title":"Smoke shop"},{"url":"https://vape.example.org","title":"Vape shop"},{"url":"https://head.example.org","title":"Head shop"}]}}`))
	}))
	defer server.Close()
	client := NewBraveClient(BraveConfig{Enabled: true, APIKey: "synthetic-only"}, server.Client())
	client.endpoint = server.URL
	query := BraveQuery{Query: "bakery supplies", Count: 5, Country: "US"}
	page, err := previewSearch(context.Background(), query, client)
	if err != nil || !page.Ephemeral || page.RequestsUsed != 1 || calls.Load() != 1 || len(page.Results) != 1 || page.ExcludedResults != 3 {
		t.Fatalf("preview semantics: %#v %v", page, err)
	}
	// The persistent adapter remains closed with the identical provider config.
	if _, err = client.Search(context.Background(), query); err != ErrStorageRightsRequired || calls.Load() != 1 {
		t.Fatal("preview granted storage rights", err)
	}
	query.Count = 21
	if _, err = previewSearch(context.Background(), query, client); err == nil || calls.Load() != 1 {
		t.Fatal("unbounded preview reached provider")
	}
}

func TestLocalPreviewBraveTwentyKeepsOtherProviderLimits(t *testing.T) {
	enabledSearch(t)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("count") != "20" {
			t.Error("Brave twenty-result request was changed")
		}
		rows := make([]map[string]string, 20)
		for i := range rows {
			rows[i] = map[string]string{"url": "https://food.example.org/supply/" + strconv.Itoa(i), "title": "Foodservice bakery supplies"}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"web": map[string]any{"results": rows}})
	}))
	defer server.Close()
	client := NewBraveClient(BraveConfig{Enabled: true, APIKey: "synthetic-only"}, server.Client())
	client.endpoint = server.URL
	input := LocalProviderQuery{Provider: "brave", Query: "bakery supplies", Count: 20}
	if err := validateLocalQuery(input); err != nil {
		t.Fatal("generic validation rejected Brave twenty-result preview")
	}
	page, err := previewSearch(context.Background(), BraveQuery{Query: input.Query, Count: input.Count}, client)
	if err != nil || !page.Ephemeral || page.RequestsUsed != 1 || calls.Load() != 1 || len(page.Results) != 20 {
		t.Fatal("twenty-result preview must use one bounded request without storage rights")
	}
	for _, provider := range []string{"serper", "tavily", "exa", "hunter"} {
		input.Provider, input.Count, input.Domain = provider, 11, "food.example.org"
		if err := validateLocalQuery(input); err == nil {
			t.Errorf("%s accepted more than its existing ten-result limit", provider)
		}
	}
	input.Provider, input.Count = "brave", 21
	if err := validateLocalQuery(input); err == nil || calls.Load() != 1 {
		t.Fatal("out-of-range queries must not reach the provider")
	}
}

func TestLocalPreviewNonlocalRefusedBeforeConfiguration(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	if _, err := PreviewLocalSearch(context.Background(), BraveQuery{Query: "test", Count: 1}); err == nil {
		t.Fatal("nonlocal preview accepted")
	}
}
