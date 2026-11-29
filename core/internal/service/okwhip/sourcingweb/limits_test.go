package sourcingweb

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDomainThrottleSharesSubdomainsAndCancels(t *testing.T) {
	f, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := parseURL("https://example.com/a")
	second, _ := parseURL("https://target.example.com/b")
	if err = f.waitDomain(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err = f.waitDomain(ctx, second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("rate wait ignored cancellation")
	}
	f.mu.Lock()
	size := len(f.next)
	f.mu.Unlock()
	if size != 1 {
		t.Fatalf("subdomains did not share throttle: %d", size)
	}
}

func TestRateBookBounded(t *testing.T) {
	f, _ := New(Options{})
	for i := 0; i < maxOrigins; i++ {
		f.next[string(rune(i))+".example"] = time.Now().Add(time.Minute)
	}
	u, _ := parseURL("https://example.com/")
	if err := f.waitDomain(context.Background(), u); !errors.Is(err, ErrRateLimit) {
		t.Fatal(err)
	}
	if len(f.next) != maxOrigins {
		t.Fatal("rate map grew beyond cap")
	}
}

func TestGlobalConcurrencyBoundAndContextWait(t *testing.T) {
	var active, peak atomic.Int32
	first := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		n := active.Add(1)
		defer active.Add(-1)
		for {
			old := peak.Load()
			if old >= n || peak.CompareAndSwap(old, n) {
				break
			}
		}
		once.Do(func() { close(first) })
		select {
		case <-release:
			servePage(w, "done")
		case <-r.Context().Done():
		}
	}, nil)
	fixture.fetcher.sem = make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/a"); done <- err }()
	select {
	case <-first:
	case <-time.After(time.Second):
		t.Fatal("first request not active")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	_, err := fixture.fetcher.Fetch(ctx, "https://example.com/b")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if peak.Load() != 1 {
		t.Fatalf("concurrent pages %d", peak.Load())
	}
}

func TestCachedRobotsExpiresAndLoadingCoalesces(t *testing.T) {
	var requests atomic.Int32
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			requests.Add(1)
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		servePage(w, "ok")
	}, nil)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/a"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if requests.Load() != 1 {
		t.Fatalf("parallel robots requests %d", requests.Load())
	}
	fixture.fetcher.mu.Lock()
	fixture.fetcher.robots["https://example.com"].until = time.Now().Add(-time.Second)
	fixture.fetcher.mu.Unlock()
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/b"); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatal("stale robots cached indefinitely")
	}
}

func TestInitialDNSDenialMakesNoNetworkRequest(t *testing.T) {
	var requests atomic.Int32
	resolver := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("169.254.169.254")}, nil
	})
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }, resolver)
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/"); err == nil {
		t.Fatal("initial private DNS accepted")
	}
	if requests.Load() != 0 || len(fixture.dials) != 0 {
		t.Fatal("denied DNS reached a socket")
	}
}

func TestRedirectSameHostResolvesAgain(t *testing.T) {
	var lookups, pages atomic.Int32
	resolver := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		if lookups.Add(1) > 2 {
			return []netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			serveRobots(w, "User-agent: *\nAllow: /\n")
			return
		}
		pages.Add(1)
		w.Header().Set("Location", "/redirected")
		w.WriteHeader(302)
	}, resolver)
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/start"); !errors.Is(err, ErrAddress) {
		t.Fatal(err)
	}
	if pages.Load() != 1 || lookups.Load() != 3 {
		t.Fatalf("pages=%d DNS=%d", pages.Load(), lookups.Load())
	}
}

func TestRobotsCacheCapacityAndCanceledReservation(t *testing.T) {
	f, _ := New(Options{})
	for i := 0; i < maxOrigins; i++ {
		f.robots[string(rune(i))] = &robotsEntry{ready: make(chan struct{})}
	}
	u, _ := parseURL("https://example.com/")
	if _, err := f.rulesFor(context.Background(), u); !errors.Is(err, ErrRateLimit) {
		t.Fatal(err)
	}
	if len(f.robots) != maxOrigins {
		t.Fatal("robots cache exceeded cap")
	}
	next := time.Now().Add(time.Minute)
	f.next["example.com"] = next
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := f.waitDomain(ctx, u); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if !f.next["example.com"].Equal(next) {
		t.Fatal("canceled request reserved future capacity")
	}
}

func TestTLSVerificationNotBypassed(t *testing.T) {
	fixture := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) { serveRobots(w, "User-agent: *\nAllow: /\n") }, nil)
	fixture.fetcher.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = nil
	if _, err := fixture.fetcher.Fetch(context.Background(), "https://example.com/"); !errors.Is(err, ErrRobotsUnknown) {
		t.Fatalf("untrusted TLS source accepted: %v", err)
	}
}

func TestHTMLMalformedHiddenAndDepth(t *testing.T) {
	text, err := htmlText(context.Background(), []byte(`<p>visible</p><div hidden/>hidden<script>code</script>`))
	if err != nil || text != " visible  " {
		t.Fatalf("malformed hidden text %q %v", text, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = htmlText(ctx, []byte("<p>x</p>")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
