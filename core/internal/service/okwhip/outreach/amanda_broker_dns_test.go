package outreach

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"

	dns "golang.org/x/net/dns/dnsmessage"
)

// This fake is the entire HTTP transport. It never resolves the endpoint,
// dials a socket, or sends a customer's data anywhere.
type amandaDoHFixture struct {
	t    *testing.T
	mode string
	mu   sync.Mutex
	seen map[dns.Type]bool
}

func (f *amandaDoHFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(reason string) (*http.Response, error) {
		f.t.Error(reason)
		return nil, errors.New("invalid synthetic DNS request")
	}
	raw := req.URL.Query().Get("dns")
	if req.Method != http.MethodGet || req.URL.String() != "https://cloudflare-dns.com/dns-query?dns="+raw ||
		req.Host != "cloudflare-dns.com" || req.Header.Get("Accept") != "application/dns-message" || req.Body != nil {
		return fail("unexpected resolver request or forwarded redirect")
	}
	for key := range req.Header {
		if key != "Accept" && key != "User-Agent" {
			return fail("unexpected header on public DNS query")
		}
	}
	wire, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	var q dns.Message
	if err != nil || q.Unpack(wire) != nil || q.Response || len(q.Questions) != 1 ||
		len(q.Answers)+len(q.Authorities)+len(q.Additionals) != 0 {
		return fail("expected only one RFC 8484 wire question")
	}
	question := q.Questions[0]
	kind := question.Type
	if question.Name.String() != "example.com." || question.Class != dns.ClassINET ||
		(kind != dns.TypeMX && kind != dns.TypeA && kind != dns.TypeAAAA) ||
		(len(f.seen) == 0 && kind != dns.TypeMX) || f.seen[kind] {
		return fail("unexpected query name, class, record type, or retry")
	}
	f.seen[kind] = true
	if f.mode == "network-error" {
		return nil, errors.New("synthetic transport error")
	}
	if req.Context().Err() != nil {
		return nil, req.Context().Err()
	}
	answer := dns.Message{Header: dns.Header{ID: q.ID, Response: true, RecursionAvailable: true, RecursionDesired: true}, Questions: q.Questions}
	record := func(body dns.ResourceBody) dns.Resource {
		return dns.Resource{Header: dns.ResourceHeader{Name: question.Name, Class: dns.ClassINET, TTL: 60}, Body: body}
	}
	mx := record(&dns.MXResource{Pref: 10, MX: dns.MustNewName("mail.example.com.")})
	soa := record(&dns.SOAResource{NS: dns.MustNewName("ns.example.com."), MBox: dns.MustNewName("hostmaster.example.com."), Serial: 1, MinTTL: 60})
	switch {
	case f.mode == "implicit-v4" && kind == dns.TypeA:
		answer.Answers = []dns.Resource{record(&dns.AResource{A: [4]byte{192, 0, 2, 17}})}
	case f.mode == "implicit-v6" && kind == dns.TypeAAAA:
		answer.Answers = []dns.Resource{record(&dns.AAAAResource{AAAA: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 1}})}
	case f.mode == "implicit-v4" || f.mode == "implicit-v6" || f.mode == "no-data" || f.mode == "nxdomain":
		answer.Authorities = []dns.Resource{soa}
		if f.mode == "nxdomain" {
			answer.RCode = dns.RCodeNameError
		}
	case f.mode == "null":
		answer.Answers = []dns.Resource{record(&dns.MXResource{MX: dns.MustNewName(".")})}
	case f.mode == "unrelated-soa":
		soa.Header.Name = dns.MustNewName("example.org.")
		answer.Authorities = []dns.Resource{soa}
	case f.mode == "empty":
		// A bare NOERROR answer without authority is inconclusive.
	default:
		answer.Answers = []dns.Resource{mx}
	}
	status := http.StatusOK
	header := http.Header{"Content-Type": {"application/dns-message"}}
	switch f.mode {
	case "http-error":
		status = http.StatusServiceUnavailable
	case "redirect":
		status = http.StatusFound
		header.Set("Location", "https://other.example.org/not-dns")
	case "content-type":
		header.Set("Content-Type", "text/html")
	case "wrong-question":
		answer.Questions[0].Name = dns.MustNewName("other.example.org.")
	case "wrong-owner":
		answer.Answers[0].Header.Name = dns.MustNewName("other.example.org.")
	case "wrong-type":
		answer.Questions[0].Type = dns.TypeA
	case "wrong-id":
		answer.ID++
	case "truncated":
		answer.Truncated = true
	case "server-failure":
		answer.RCode = dns.RCodeServerFailure
	}
	body, err := answer.Pack()
	if err != nil {
		return fail("cannot pack synthetic DNS response")
	}
	if f.mode == "malformed" {
		body = body[:5]
	} else if f.mode == "oversized" {
		body = append(body, make([]byte, 65536)...)
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}

func TestAmandaBrokerDNS(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{
		{"mx", "mx"}, {"null", "no_mail"}, {"implicit-v4", "fallback"}, {"implicit-v6", "fallback"},
		{"no-data", "no_route"}, {"nxdomain", "no_route"}, {"empty", "unknown"}, {"unrelated-soa", "unknown"},
		{"wrong-question", "unknown"}, {"wrong-owner", "unknown"}, {"wrong-type", "unknown"}, {"wrong-id", "unknown"},
		{"server-failure", "unknown"}, {"truncated", "unknown"}, {"malformed", "unknown"}, {"oversized", "unknown"},
		{"content-type", "unknown"}, {"network-error", "unknown"}, {"http-error", "unknown"}, {"redirect", "unknown"}, {"canceled", "unknown"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			transport := &amandaDoHFixture{t: t, mode: tc.mode, seen: make(map[dns.Type]bool)}
			client := &http.Client{Transport: transport}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.mode == "canceled" {
				cancel()
			}
			got := amandaMailRoute(ctx, amandaBrokerDNS{client: client}, "example.com")
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
			transport.mu.Lock()
			defer transport.mu.Unlock()
			if tc.mode == "canceled" {
				if len(transport.seen) != 0 {
					t.Fatal("canceled lookup reached the transport")
				}
				return
			}
			if !transport.seen[dns.TypeMX] {
				t.Fatal("expected MX lookup")
			}
			if tc.mode == "no-data" && (!transport.seen[dns.TypeA] || !transport.seen[dns.TypeAAAA]) {
				t.Fatal("no_route without checking both implicit mail routes")
			}
			if (tc.mode == "mx" || tc.mode == "null" || tc.mode == "http-error" || tc.mode == "redirect") && len(transport.seen) != 1 {
				t.Fatal("unexpected fallback lookup")
			}
		})
	}
}

func TestAmandaBrokerDNSProductionNeverFallsBack(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "")
	t.Setenv("BILLIONMAIL_AI_BROKER_TOKEN_FILE", "")
	for _, enabled := range []string{"false", "true"} {
		t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", enabled)
		if resolver, err := amandaDomainResolver(); err == nil || resolver != nil {
			t.Fatal("missing or misconfigured broker allowed direct production DNS")
		}
	}
}
