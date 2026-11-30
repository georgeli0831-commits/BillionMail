package sourcingweb

import (
	"billionmail-core/internal/service/brokerhttp"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxAPIRequest = 128 << 10
const maxAPIResponse = 1 << 20

// NewAPIClient is for an operator-configured model API, not website research.
// It uses the same all-address validation, pinned dialing and TLS verification
// as source fetching. API requests do not apply robots rules. Credentials may
// reach only this fixed HTTPS origin; redirects are never followed.
func NewAPIClient(baseURL string, timeout time.Duration) (*http.Client, error) {
	u, err := parseURL(baseURL)
	if err != nil || u.RawQuery != "" || timeout <= 0 || timeout > 30*time.Second {
		return nil, ErrURL
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: -1}
	f := newFetcher(Options{}, net.DefaultResolver, dialer.DialContext, nil)
	transport, err := brokerhttp.Transport("ai", f.client.Transport)
	if err != nil {
		return nil, err
	}
	return apiClient(u, timeout, transport), nil
}

func apiClient(base *url.URL, timeout time.Duration, transport http.RoundTripper) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: apiTransport{origin: base.Scheme + "://" + base.Host, next: transport}}
}

type apiTransport struct {
	origin string
	next   http.RoundTripper
}

func (t apiTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	u, err := parseURL(request.URL.String())
	if err != nil || u.Scheme+"://"+u.Host != t.origin || u.RawQuery != "" {
		return nil, ErrURL
	}
	if request.Host != "" {
		if strings.ContainsAny(request.Host, "/\\?#@") {
			return nil, ErrURL
		}
		authority, err := parseURL("https://" + request.Host)
		if err != nil || authority.Host != u.Host {
			return nil, ErrURL
		}
	}
	if request.Method != "POST" && request.Method != "GET" {
		return nil, ErrURL
	}
	if request.ContentLength > maxAPIRequest {
		return nil, ErrBodyLimit
	}
	copy := request.Clone(request.Context())
	copy.URL = u
	copy.Host = u.Host
	if request.Body != nil {
		body, readErr := readAPIBody(request.Context(), request.Body, maxAPIRequest)
		if readErr != nil {
			return nil, readErr
		}
		copy.Body = io.NopCloser(bytes.NewReader(body))
		copy.ContentLength = int64(len(body))
	}
	response, err := t.next.RoundTrip(copy)
	if err != nil {
		return nil, err
	}
	if response.ContentLength > maxAPIResponse {
		response.Body.Close()
		return nil, ErrBodyLimit
	}
	body, err := readAPIBody(request.Context(), response.Body, maxAPIResponse)
	if err != nil {
		return nil, err
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	response.ContentLength = int64(len(body))
	return response, nil
}
func readAPIBody(ctx context.Context, body io.ReadCloser, max int64) ([]byte, error) {
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, max+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	if int64(len(raw)) > max {
		return nil, ErrBodyLimit
	}
	return raw, nil
}
