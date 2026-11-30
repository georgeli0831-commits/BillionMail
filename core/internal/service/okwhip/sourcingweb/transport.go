package sourcingweb

import (
	"billionmail-core/internal/service/brokerhttp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/net/publicsuffix"
)

type dialContext func(context.Context, string, string) (net.Conn, error)

type budgetContextKey struct{}
type requestBudgetError struct{ cause error }

func (e *requestBudgetError) Error() string { return "source HTTP request budget refused" }
func (e *requestBudgetError) Unwrap() error { return e.cause }

// Resolver, dialer and roots are unexported deterministic test seams. Production
// New always uses the OS resolver, literal-address dialer and normal trust store.
func newFetcher(o Options, resolver ipResolver, dial dialContext, roots *x509.CertPool) *Fetcher {
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true, ForceAttemptHTTP2: false,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, NextProtos: []string{"http/1.1"}},
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 5 * time.Second,
		ExpectContinueTimeout: time.Second, MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: 2,
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" {
			return nil, ErrAddress
		}
		addresses, err := resolvePublic(ctx, resolver, host)
		if err != nil {
			return nil, err
		}
		// Dial the checked literal, never the hostname: no second DNS lookup.
		return dial(ctx, "tcp", net.JoinHostPort(addresses[0].String(), "443"))
	}
	var selected http.RoundTripper = transport
	if brokerhttp.Enabled() {
		var err error
		selected, err = brokerhttp.Transport("web", transport)
		if err != nil {
			selected = unavailableWebTransport{}
		}
	}
	return &Fetcher{options: o, client: &http.Client{Transport: selected, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, sem: make(chan struct{}, o.MaxConcurrent), robots: map[string]*robotsEntry{}, next: map[string]time.Time{}}
}

type unavailableWebTransport struct{}

func (unavailableWebTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, ErrUnavailable
}

func (f *Fetcher) waitDomain(ctx context.Context, u *url.URL) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	domain := u.Hostname()
	if shared, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
		domain = shared
	}
	now := time.Now()
	f.mu.Lock()
	for key, next := range f.next {
		if !next.After(now) {
			delete(f.next, key)
		}
	}
	next := f.next[domain]
	if next.IsZero() && len(f.next) >= maxOrigins {
		f.mu.Unlock()
		return ErrRateLimit
	}
	if next.Before(now) {
		next = now
	}
	// A request that cannot reach its slot before cancellation must not reserve
	// more future slots and progressively lock out all later runs.
	if deadline, ok := ctx.Deadline(); ok && next.After(deadline) {
		f.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	f.next[domain] = next.Add(f.options.MinInterval)
	f.mu.Unlock()
	delay := time.Until(next)
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *Fetcher) get(ctx context.Context, u *url.URL, limit int64) (*http.Response, []byte, error) {
	if err := f.waitDomain(ctx, u); err != nil {
		return nil, nil, err
	}
	if before, ok := ctx.Value(budgetContextKey{}).(func(context.Context) error); ok {
		if err := before(ctx); err != nil {
			return nil, nil, &requestBudgetError{err}
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, ErrURL
	}
	request.Header.Set("User-Agent", UserAgent)
	request.Header.Set("Accept", "text/html, text/plain;q=0.9")
	response, err := f.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, ErrAddress) {
			return nil, nil, ErrAddress
		}
		return nil, nil, ErrUnavailable
	}
	defer response.Body.Close()
	if redirect(response.StatusCode) {
		return response, nil, nil
	}
	if response.Header.Get("Content-Encoding") != "" {
		return nil, nil, ErrContentType
	}
	if response.ContentLength > limit {
		return nil, nil, ErrBodyLimit
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, ErrUnavailable
	}
	if int64(len(body)) > limit {
		return nil, nil, ErrBodyLimit
	}
	return response, body, nil
}

func redirect(status int) bool {
	return status == 301 || status == 302 || status == 303 || status == 307 || status == 308
}

func nextURL(current *url.URL, response *http.Response) (*url.URL, error) {
	location, err := response.Location()
	if err != nil {
		return nil, ErrURL
	}
	return parseURL(current.ResolveReference(location).String())
}
