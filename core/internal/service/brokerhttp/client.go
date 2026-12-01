// Package brokerhttp connects the opt-in local functional profile to its
// structured HTTPS broker. It never installs a global proxy or opens a tunnel.
package brokerhttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var ErrBroker = errors.New("local HTTPS broker unavailable or request refused")

func Enabled() bool { return os.Getenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED") == "true" }

// Client preserves the existing direct production client when the separate
// local profile is off. An invalid enabled configuration never falls back.
func Client(purpose string, timeout time.Duration) (*http.Client, error) {
	next := http.DefaultTransport.(*http.Transport).Clone()
	next.Proxy = nil
	transport, err := Transport(purpose, next)
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func Transport(purpose string, fallback http.RoundTripper) (http.RoundTripper, error) {
	if !Enabled() {
		return fallback, nil
	}
	if purpose != "ai" && purpose != "search" && purpose != "web" && purpose != "auth" && purpose != "whatsapp" && purpose != "mail" {
		return nil, ErrBroker
	}
	u, err := url.Parse(os.Getenv("BILLIONMAIL_AI_BROKER_URL"))
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.Port() != "8088" {
		return nil, ErrBroker
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return nil, ErrBroker
	}
	token, err := privateToken(os.Getenv("BILLIONMAIL_AI_BROKER_TOKEN_FILE"))
	if err != nil {
		return nil, err
	}
	next := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, ResponseHeaderTimeout: 30 * time.Second, MaxResponseHeaderBytes: 32 << 10}
	return &transport{endpoint: u.String() + "/v1/request", token: token, purpose: purpose, next: next}, nil
}

type envelope struct {
	Purpose string            `json:"purpose"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"body"`
}
type transport struct {
	endpoint, token, purpose string
	next                     http.RoundTripper
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Context().Err() != nil {
		return nil, r.Context().Err()
	}
	if r.URL == nil || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Fragment != "" || (r.URL.Port() != "" && r.URL.Port() != "443") || r.URL.Hostname() == "" {
		return nil, ErrBroker
	}
	if r.Method != "GET" && r.Method != "POST" {
		return nil, ErrBroker
	}
	body := []byte(nil)
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
		r.Body.Close()
		if err != nil || len(body) > 2<<20 {
			return nil, ErrBroker
		}
	}
	headers := map[string]string{}
	for _, key := range []string{"Authorization", "Content-Type", "Accept", "Anthropic-Version", "X-Api-Key", "X-Subscription-Token", "User-Agent", "Idempotency-Key"} {
		value := r.Header.Get(key)
		if strings.ContainsAny(value, "\r\n") || len(value) > 8192 {
			return nil, ErrBroker
		}
		if value != "" {
			headers[key] = value
		}
	}
	raw, err := json.Marshal(envelope{Purpose: t.purpose, Method: r.Method, URL: r.URL.String(), Headers: headers, Body: body})
	if err != nil {
		return nil, ErrBroker
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, t.endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, ErrBroker
	}
	request.Header.Set("Authorization", "Bearer "+t.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := t.next.RoundTrip(request)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		return nil, ErrBroker
	}
	response.Request = r
	response.Body = &boundedBody{ReadCloser: response.Body, left: 8 << 20}
	return response, nil
}

type boundedBody struct {
	io.ReadCloser
	left int64
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		b.Close()
		return 0, ErrBroker
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	return n, err
}
