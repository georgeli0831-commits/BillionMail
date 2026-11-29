package sourcingweb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAPIClientFixedOriginAndByteLimits(t *testing.T) {
	var hits atomic.Int64
	f := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/large" {
			_, _ = io.WriteString(w, strings.Repeat("x", maxAPIResponse+1))
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}, nil)
	u, _ := url.Parse("https://example.com/v1")
	client := apiClient(u, time.Second, f.fetcher.client.Transport)
	response, err := client.Post("https://example.com/v1/chat/completions", "application/json", strings.NewReader(`{"model":"synthetic"}`))
	if err != nil {
		t.Fatal("fixed-origin API request failed", err)
	}
	response.Body.Close()
	if hits.Load() != 1 {
		t.Fatal("API client used robots or extra requests")
	}
	response, err = client.Get("https://example.com:443/v1")
	if err != nil {
		t.Fatal("explicit standard HTTPS port refused", err)
	}
	response.Body.Close()
	for _, raw := range []string{"https://target.example.org/v1/chat/completions", "http://example.com/v1", "https://127.0.0.1/v1", "https://example.com/v1?key=private"} {
		if _, err := client.Get(raw); err == nil {
			t.Fatal("origin/private/query boundary accepted")
		}
	}
	if _, err := client.Post("https://example.com/v1", "application/json", strings.NewReader(strings.Repeat("x", maxAPIRequest+1))); !errors.Is(err, ErrBodyLimit) {
		t.Fatal("request limit missing", err)
	}
	if hits.Load() != 2 {
		t.Fatal("refused request reached source")
	}
	if _, err := client.Get("https://example.com/large"); !errors.Is(err, ErrBodyLimit) {
		t.Fatal("response limit missing", err)
	}
}
func TestAPIClientDoesNotFollowRedirectOrDisableTLS(t *testing.T) {
	var hits atomic.Int64
	f := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "https://target.example.org/v1", http.StatusTemporaryRedirect)
	}, nil)
	u, _ := url.Parse("https://example.com")
	client := apiClient(u, time.Second, f.fetcher.client.Transport)
	response, err := client.Get("https://example.com/v1")
	if err != nil || response.StatusCode != 307 || hits.Load() != 1 {
		t.Fatal("redirect followed")
	}
	response.Body.Close()
	transport := f.fetcher.client.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.RootCAs = nil
	if _, err := apiClient(u, time.Second, transport).Get("https://example.com/v1"); err == nil {
		t.Fatal("untrusted TLS accepted")
	}
}
func TestAPIClientCancellationAbortsActualRequest(t *testing.T) {
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	f := newWebFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(entered)
		<-r.Context().Done()
		close(cancelled)
	}, nil)
	u, _ := url.Parse("https://example.com")
	client := apiClient(u, time.Second, f.fetcher.client.Transport)
	ctx, cancel := context.WithCancel(context.Background())
	request, _ := http.NewRequestWithContext(ctx, "POST", "https://example.com/v1", strings.NewReader(`{}`))
	done := make(chan error, 1)
	go func() { _, err := client.Do(request); done <- err }()
	<-entered
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled API succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("caller cancellation did not unblock")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("actual remote request not cancelled")
	}
}
func TestProductionAPIClientHasNoPublicBypass(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://127.0.0.1", "https://cdn.billionmail.com", "https://user@example.com", "https://example.com?key=x"} {
		if _, err := NewAPIClient(raw, time.Second); err == nil {
			t.Fatal("unsafe API endpoint accepted", raw)
		}
	}
	if _, err := NewAPIClient("https://example.com/v1", 31*time.Second); err == nil {
		t.Fatal("unbounded model timeout accepted")
	}
}
