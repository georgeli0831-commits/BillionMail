package sourcingweb

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchTextRobotsCacheAndSafeHeaders(t *testing.T) {
	var robots, pages atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Error("unexpected credential header")
		}
		if r.Header.Get("User-Agent") != UserAgent {
			t.Error("wrong bot identity")
		}
		if r.URL.Path == "/robots.txt" {
			robots.Add(1)
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		pages.Add(1)
		servePage(w, `<html><head><title>Hidden head</title><script>secret code</script></head><body><h1>公开公司</h1><p>Bakery &amp; foodservice</p><div hidden>private hidden</div><span aria-hidden="true">aria hidden</span><p style="display: none">style hidden</p><noscript>fallback hidden</noscript><script>alert('secret')</script><style>style rule</style><a href="x">Contact us</a></body></html>`)
	}, nil)
	for i := 0; i < 2; i++ {
		page, err := fixture.fetcher.Fetch(context.Background(), "https://EXAMPLE.com:443/about")
		if err != nil {
			t.Fatal(err)
		}
		if page.SourceURL != "https://example.com/about" || page.Text != "公开公司 Bakery & foodservice Contact us" || len(page.ContentHash) != 64 || page.RetrievedAt <= 0 || page.ContentType != "text/html" {
			t.Fatalf("bad page %+v", page)
		}
	}
	if robots.Load() != 1 || pages.Load() != 2 {
		t.Fatalf("robots=%d pages=%d", robots.Load(), pages.Load())
	}
	transport := fixture.fetcher.client.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("insecure transport")
	}
}

func TestFetchRejectsDNSRebindingAndRedirects(t *testing.T) {
	var lookups, pages atomic.Int32
	resolver := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		if lookups.Add(1) > 1 {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		pages.Add(1)
		servePage(w, "unreachable")
	}, resolver)
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/"); !errors.Is(err, ErrAddress) {
		t.Fatalf("rebind error %v", err)
	}
	if pages.Load() != 0 {
		t.Fatal("private page reached")
	}
	for _, destination := range []string{"http://example.com/plain", "https://127.0.0.1/private", "https://cdn.billionmail.com/private", "https://example.com:8443/private"} {
		f := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/robots.txt" {
				serveRobots(w, "User-agent: *\nAllow: /\n")
				return
			}
			w.Header().Set("Location", destination)
			w.WriteHeader(302)
		}, nil)
		if _, err := f.fetcher.Fetch(context.Background(), "https://example.com/start"); err == nil {
			t.Errorf("redirect accepted %s", destination)
		}
	}
}

func TestRedirectTargetRobotsCheckedAndLimit(t *testing.T) {
	var targetPages atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			if r.Host == "target.example.org" {
				serveRobots(w, "User-agent: *\nDisallow: /\n")
			} else {
				serveRobots(w, "User-agent: *\nAllow: /\n")
			}
			return
		}
		if r.Host == "target.example.org" {
			targetPages.Add(1)
			servePage(w, "must not fetch")
			return
		}
		w.Header().Set("Location", "https://target.example.org/private")
		w.WriteHeader(302)
	}, nil)
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/start"); !errors.Is(err, ErrRobotsDenied) {
		t.Fatal(err)
	}
	if targetPages.Load() != 0 {
		t.Fatal("redirect bypassed robots")
	}
	loop := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		w.Header().Set("Location", "/again")
		w.WriteHeader(302)
	}, nil)
	if _, err := loop.fetcher.Fetch(context.Background(), "https://example.com/start"); !errors.Is(err, ErrRedirectLimit) {
		t.Fatal(err)
	}
}

func TestRobotsFailureStatusAndLimits(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		body    string
		allowed bool
	}{
		{"missing", 404, "", true}, {"gone", 410, "", true}, {"denied", 403, "", false}, {"auth", 401, "", false}, {"server", 503, "", false}, {"limited", 429, "", false}, {"large", 200, strings.Repeat("a", MaxRobotsBytes+1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var pages atomic.Int32
			fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					w.Header().Set("Content-Type", "text/plain")
					w.WriteHeader(test.status)
					_, _ = w.Write([]byte(test.body))
					return
				}
				pages.Add(1)
				servePage(w, "ok")
			}, nil)
			_, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/")
			if (err == nil) != test.allowed || pages.Load() > 0 && !test.allowed {
				t.Fatalf("err%v pages%d", err, pages.Load())
			}
		})
	}
}

func TestPageBodyLimitsAndTypes(t *testing.T) {
	for _, mode := range []string{"plain-large", "gzip-large", "json", "status"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					serveRobots(w, "User-agent: *\nAllow: /\n")
					return
				}
				w.Header().Set("Content-Type", "text/plain")
				switch mode {
				case "plain-large":
					_, _ = w.Write([]byte(strings.Repeat("a", MaxPageBytes+1)))
				case "gzip-large":
					w.Header().Set("Content-Encoding", "gzip")
					z := gzip.NewWriter(w)
					_, _ = z.Write([]byte(strings.Repeat("a", MaxPageBytes+1)))
					_ = z.Close()
				case "json":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"x":1}`))
				case "status":
					w.WriteHeader(500)
				}
			}, nil)
			_, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/")
			if err == nil {
				t.Fatal("oversized/unsupported source accepted")
			}
			if strings.Contains(mode, "large") && !errors.Is(err, ErrBodyLimit) {
				t.Fatalf("body limit err %v", err)
			}
		})
	}
}

func TestCancelStopsActiveRequest(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		close(started)
		<-r.Context().Done()
		close(stopped)
	}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := fixture.fetcher.Fetch(ctx, "https://example.com/slow"); result <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("fetch did not cancel")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("network request survived cancellation")
	}
}
