package sourcingweb

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestHTTPBudgetCountsRobotsPagesAndRedirects(t *testing.T) {
	var actual, charged atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		actual.Add(1)
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		if r.URL.Path == "/start" {
			w.Header().Set("Location", "/final")
			w.WriteHeader(302)
			return
		}
		servePage(w, "evidence")
	}, nil)
	before := func(context.Context) error { charged.Add(1); return nil }
	if _, err := fixture.fetcher.FetchBudget(context.Background(), "https://example.com/start", before); err != nil {
		t.Fatal(err)
	}
	if actual.Load() != 3 || charged.Load() != 3 {
		t.Fatalf("actual%d charged%d", actual.Load(), charged.Load())
	}
	if _, err := fixture.fetcher.FetchBudget(context.Background(), "https://example.com/final", before); err != nil {
		t.Fatal(err)
	}
	if actual.Load() != 4 || charged.Load() != 4 {
		t.Fatal("cached robots incorrectly charged")
	}
}

func TestHTTPBudgetRefusalBeforeNetworkAndNotCached(t *testing.T) {
	var actual atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		actual.Add(1)
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		servePage(w, "ok")
	}, nil)
	denied := errors.New("synthetic budget exhausted")
	_, err := fixture.fetcher.FetchBudget(context.Background(), "https://example.com/", func(context.Context) error { return denied })
	if !errors.Is(err, denied) || actual.Load() != 0 || len(fixture.dials) != 0 {
		t.Fatalf("budget denied after network: %v %d", err, actual.Load())
	}
	fixture.fetcher.mu.Lock()
	cacheSize := len(fixture.fetcher.robots)
	fixture.fetcher.mu.Unlock()
	if cacheSize != 0 {
		t.Fatal("run-specific refusal poisoned shared robots cache")
	}
	if _, err = fixture.fetcher.Fetch(context.Background(), "https://example.com/"); err != nil {
		t.Fatalf("later run poisoned: %v", err)
	}
	if actual.Load() != 2 {
		t.Fatal("later run did not fetch robots and page")
	}
}

func TestHTTPBudgetStopsAfterAllowedRobots(t *testing.T) {
	var actual, charges atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		actual.Add(1)
		serveRobots(w, "User-agent: *\nAllow: /\n")
	}, nil)
	denied := errors.New("synthetic limit")
	_, err := fixture.fetcher.FetchBudget(context.Background(), "https://example.com/", func(context.Context) error {
		if charges.Add(1) > 1 {
			return denied
		}
		return nil
	})
	if !errors.Is(err, denied) || actual.Load() != 1 {
		t.Fatalf("page fetched beyond budget: %v %d", err, actual.Load())
	}
}
