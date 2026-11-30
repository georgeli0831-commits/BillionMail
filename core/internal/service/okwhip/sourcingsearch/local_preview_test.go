package sourcingsearch

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	query.Count = 11
	if _, err = previewSearch(context.Background(), query, client); err == nil || calls.Load() != 1 {
		t.Fatal("unbounded preview reached provider")
	}
}

func TestLocalPreviewNonlocalRefusedBeforeConfiguration(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	if _, err := PreviewLocalSearch(context.Background(), BraveQuery{Query: "test", Count: 1}); err == nil {
		t.Fatal("nonlocal preview accepted")
	}
}
