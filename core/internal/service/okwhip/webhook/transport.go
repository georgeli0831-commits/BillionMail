package webhook

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const postTimeout = 10 * time.Second

type httpSender interface {
	Do(*http.Request) (*http.Response, error)
}
type dialContext func(context.Context, string, string) (net.Conn, error)

func newSender(cfg Config) *http.Client {
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: -1}
	return guardedClient(cfg.endpoint, net.DefaultResolver, dialer.DialContext)
}

// The resolver/dialer parameters are internal test seams. Production always uses
// net.DefaultResolver and a literal-address net.Dialer with these same checks.
func guardedClient(endpoint *url.URL, resolver ipResolver, dial dialContext) *http.Client {
	host := endpoint.Hostname()
	port := endpoint.Port()
	if port == "" {
		port = "443"
	}
	transport := &http.Transport{
		Proxy: nil, DialTLS: nil, DialTLSContext: nil,
		DisableKeepAlives: true, DisableCompression: true, ForceAttemptHTTP2: false,
		TLSNextProto:        make(map[string]func(string, *tls.Conn) http.RoundTripper),
		TLSClientConfig:     &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 5 * time.Second,
		ExpectContinueTimeout: time.Second, MaxResponseHeaderBytes: 32 << 10,
		MaxConnsPerHost: 2,
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		requestedHost, requestedPort, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(requestedHost, host) || requestedPort != port {
			return nil, errors.New("BM2: unexpected webhook destination")
		}
		addresses, err := resolvePublic(ctx, resolver, host)
		if err != nil {
			return nil, err
		}
		// The selected literal IP is dialled directly: there is no second DNS lookup.
		// A failed address is retried by the durable outbox, not an unbounded loop.
		return dial(ctx, "tcp", net.JoinHostPort(addresses[0].String(), port))
	}
	return &http.Client{Transport: transport, Timeout: postTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
