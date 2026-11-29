package sourcingsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func enabledSearch(t *testing.T) {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
}

func TestBraveConfigurationStopsBeforeNetwork(t *testing.T) {
	enabledSearch(t)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web":{"results":[]}}`))
	}))
	defer server.Close()
	query := BraveQuery{Query: "synthetic public foodservice", Count: 20}
	for _, config := range []BraveConfig{{}, {Enabled: true}, {Enabled: true, APIKey: "synthetic-brave-key"}} {
		client := NewBraveClient(config, server.Client())
		client.endpoint = server.URL
		_, err := client.Search(context.Background(), query)
		if config.APIKey != "" {
			if !errors.Is(err, ErrStorageRightsRequired) {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ErrNotConfigured) {
			t.Fatal(err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unconfigured or unconfirmed provider made a request")
	}
	status := NewBraveClient(BraveConfig{Enabled: true, APIKey: "synthetic-brave-key", StorageRightsConfirmed: true}, nil).Status()
	encoded, _ := json.Marshal(status)
	if strings.Contains(string(encoded), "synthetic-brave-key") || status.State != "configured" {
		t.Fatalf("status leaked key or misreported configuration: %s", encoded)
	}
}

func TestBravePageSemanticsAndBounds(t *testing.T) {
	enabledSearch(t)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Subscription-Token") != "synthetic-brave-key" || r.URL.Query().Get("offset") != "3" || r.URL.Query().Get("count") != "20" || r.URL.Query().Get("spellcheck") != "false" || r.URL.Query().Get("text_decorations") != "false" || r.URL.Query().Get("result_filter") != "web" {
			t.Error("request contract changed")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"query":{"more_results_available":true},"web":{"results":[{"url":"https://synthetic.example.invalid/about#one","title":"Synthetic","description":"Public description"},{"url":"https://synthetic.example.invalid/about#two","title":"Duplicate"},{"url":"http://synthetic.example.invalid","title":"HTTP"},{"url":"https://127.0.0.1/private","title":"Private IP"}]}}`))
	}))
	defer server.Close()
	client := NewBraveClient(BraveConfig{Enabled: true, APIKey: "synthetic-brave-key", StorageRightsConfirmed: true}, server.Client())
	client.endpoint = server.URL
	page, err := client.Search(context.Background(), BraveQuery{Query: "cream dispenser foodservice", Count: 20, Offset: 3, Country: "US", SearchLang: "en", UILang: "en-US", Freshness: "2026-01-01to2026-10-01"})
	if err != nil || len(page.Results) != 1 || page.SkippedResults != 3 || page.NextOffset == nil || *page.NextOffset != 4 || page.RequestsUsed != 1 || calls.Load() != 1 {
		t.Fatalf("page: %#v %v", page, err)
	}
	for _, query := range []BraveQuery{{Query: "x", Count: 21}, {Query: "x", Count: 20, Offset: 10}, {Query: strings.Repeat("字", 601), Count: 20}, {Query: strings.Repeat("word ", 76), Count: 20}, {Query: "x", Count: 20, Freshness: "2026-03-02to2026-03-01"}} {
		if _, err := client.Search(context.Background(), query); err == nil {
			t.Fatal("invalid query accepted")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("invalid query reached provider")
	}
}

func TestBraveFailuresRedirectAndCancellation(t *testing.T) {
	enabledSearch(t)
	var calls, targetCalls atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalls.Add(1) }))
	defer target.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Query().Get("q") {
		case "rate":
			w.WriteHeader(429)
		case "redirect":
			w.Header().Set("Location", target.URL)
			w.WriteHeader(302)
		case "large":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat("a", 1024*1024+1)))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`not json`))
		}
	}))
	defer server.Close()
	client := NewBraveClient(BraveConfig{Enabled: true, APIKey: "synthetic-brave-key", StorageRightsConfirmed: true}, server.Client())
	client.endpoint = server.URL
	for _, query := range []string{"rate", "redirect", "large", "broken"} {
		_, err := client.Search(context.Background(), BraveQuery{Query: query, Count: 20})
		if query == "rate" {
			if !errors.Is(err, ErrProviderRateLimited) {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatal(err)
		}
	}
	if calls.Load() != 4 || targetCalls.Load() != 0 {
		t.Fatal("automatic retry or credential-carrying redirect occurred")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Search(ctx, BraveQuery{Query: "cancelled", Count: 20}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation not preserved: %v", err)
	}
	if client.client.Timeout != 7*time.Second {
		t.Fatal("provider request timeout missing")
	}
}
