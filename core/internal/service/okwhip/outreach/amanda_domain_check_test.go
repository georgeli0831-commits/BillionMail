package outreach

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
)

// All lookups stay in these fakes. No network, SMTP or live mailbox.
type amandaDNSStub struct {
	mx             []*net.MX
	mxErr          error
	ips            []netip.Addr
	ipErr          error
	mxHost, ipHost string
}

func (d *amandaDNSStub) LookupMX(_ context.Context, host string) ([]*net.MX, error) {
	d.mxHost = host
	return d.mx, d.mxErr
}

func (d *amandaDNSStub) LookupNetIP(_ context.Context, network, host string) ([]netip.Addr, error) {
	d.ipHost = network + ":" + host
	return d.ips, d.ipErr
}

func TestAmandaDomainCheckDNS(t *testing.T) {
	missing := &net.DNSError{IsNotFound: true}
	timeout := &net.DNSError{IsTimeout: true, IsNotFound: true}
	temp := &net.DNSError{IsTemporary: true}
	valid := &net.MX{Host: "MX.Example.org.", Pref: 10}
	null := &net.MX{Host: "."}
	for _, test := range []struct {
		label    string
		dns      amandaDNSStub
		want     string
		lookupIP bool
	}{
		{"normal", amandaDNSStub{mx: []*net.MX{valid}}, "mx", false},
		{"declines", amandaDNSStub{mx: []*net.MX{null}}, "no_mail", false},
		{"mixed", amandaDNSStub{mx: []*net.MX{null, valid}}, "unknown", false},
		{"broken null", amandaDNSStub{mx: []*net.MX{{Host: ".", Pref: 10}}}, "unknown", false},
		{"private host", amandaDNSStub{mx: []*net.MX{{Host: "mail.internal."}}}, "unknown", false},
		{"dns timeout", amandaDNSStub{mxErr: timeout}, "unknown", false},
		{"temporary", amandaDNSStub{mxErr: temp}, "unknown", false},
		{"unsupported", amandaDNSStub{mxErr: errors.New("unavailable")}, "unknown", false},
		{"implicit ipv4", amandaDNSStub{mxErr: missing, ips: []netip.Addr{netip.MustParseAddr("8.8.8.8")}}, "fallback", true},
		{"implicit ipv6", amandaDNSStub{ips: []netip.Addr{netip.MustParseAddr("2606:4700:4700::1111")}}, "fallback", true},
		{"private", amandaDNSStub{ips: []netip.Addr{netip.MustParseAddr("10.0.0.1")}}, "unknown", true},
		{"ip timeout", amandaDNSStub{ipErr: timeout}, "unknown", true},
		{"missing both", amandaDNSStub{mxErr: missing, ipErr: missing}, "no_route", true},
		{"inconclusive", amandaDNSStub{}, "unknown", true},
	} {
		t.Run(test.label, func(t *testing.T) {
			out := amandaCheckDomains(context.Background(), &test.dns, []string{"example.org"})
			wantIP := ""
			if test.lookupIP {
				wantIP = "ip:example.org."
			}
			if len(out.Rows) != 1 || out.Rows[0].Status != test.want || test.dns.mxHost != "example.org." || test.dns.ipHost != wantIP {
				t.Fatalf("result %+v, DNS %+v", out, test.dns)
			}
		})
	}
}

func TestAmandaDomainCheckLimits(t *testing.T) {
	t.Setenv(amandaOwnerEnv, "1")
	if _, err := AmandaDomainCheck(context.Background(), nil, 2, AmandaDomainCheckInput{Domains: []string{"example.org"}}); !errors.Is(err, ErrPaused) {
		t.Fatalf("non-owner %v", err)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("d%d.example.org", i)
	}
	for _, domains := range [][]string{nil, many, {"example.org", "example.org"}, {"a@example.org"}, {"example.org."}, {"bad..org"}, {"localhost"}, {"127.0.0.1"}, {"https://example.org"}, {"-bad.org"}, {"bad.org\n"}, {"mail.org:25"}, {strings.Repeat("a", 64) + ".org"}} {
		if _, err := AmandaDomainCheck(context.Background(), nil, 1, AmandaDomainCheckInput{Domains: domains}); !errors.Is(err, ErrRequest) {
			t.Errorf("accepted %v: %v", domains, err)
		}
	}
	for _, domains := range [][]string{{"mail.internal", "foo.local", "home.arpa", "example.test"}, many[:50]} {
		ctx, cancel := context.WithCancel(context.Background())
		if len(domains) == 50 {
			cancel()
		}
		dns := &amandaDNSStub{}
		out := amandaCheckDomains(ctx, dns, domains)
		cancel()
		if len(out.Rows) != len(domains) || dns.mxHost != "" || dns.ipHost != "" {
			t.Fatal("unexpected DNS lookup")
		}
		for i, row := range out.Rows {
			if row.Domain != domains[i] || row.Status != "unknown" {
				t.Fatal(row)
			}
		}
	}
}
