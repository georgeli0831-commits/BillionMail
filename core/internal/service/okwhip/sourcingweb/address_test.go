package sourcingweb

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

type resolverFunc func(context.Context, string, string) ([]netip.Addr, error)

func (r resolverFunc) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	return r(ctx, network, host)
}
func publicResolver() ipResolver {
	return resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
}

func TestRejectSourceURLs(t *testing.T) {
	for _, raw := range []string{
		"http://example.com/", "https://example.com:8443/", "https://user:secret@example.com/", "https://example.com/#fragment",
		"https://example.com/#", "https://127.0.0.1/", "https://10.2.3.4/", "https://169.254.169.254/", "https://168.63.129.16/",
		"https://[::1]/", "https://[fe80::1]/", "https://[::ffff:127.0.0.1]/", "https://[2001:db8::1]/",
		"https://100.64.0.1/", "https://192.0.2.1/", "https://198.18.0.1/", "https://localhost/", "https://test.localhost/",
		"https://a.local/", "https://a.internal/", "https://example.com./", "https://cdn.billionmail.com/", "https://x.cdn.billionmail.com/",
		" https://example.com/", "https://example.com\\@127.0.0.1/", "https://example.com:/", "https://2130706433/",
	} {
		if _, err := parseURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"https://example.com", "https://EXAMPLE.com:443/a?b=1", "https://8.8.8.8/", "https://[2606:4700:4700::1111]/", "https://例子.测试/公司"} {
		if _, err := parseURL(raw); err != nil {
			t.Errorf("public URL refused %q: %v", raw, err)
		}
	}
}

func TestAllDNSAddressesMustBePublic(t *testing.T) {
	private := []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fc00::1", "2001:db8::1", "0.0.0.0", "224.0.0.1"}
	for _, raw := range private {
		r := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(raw)}, nil
		})
		if _, err := resolvePublic(context.Background(), r, "example.com"); !errors.Is(err, ErrAddress) {
			t.Errorf("mixed DNS accepted %s", raw)
		}
	}
	if _, err := resolvePublic(context.Background(), publicResolver(), "example.com"); err != nil {
		t.Fatal(err)
	}
}

func TestProductionOptionsCannotRelaxBounds(t *testing.T) {
	for _, o := range []Options{{Timeout: 11 * time.Second}, {MinInterval: time.Millisecond}, {RobotsTTL: 25 * time.Hour}, {MaxConcurrent: 9}, {Timeout: -1}, {MaxConcurrent: -1}} {
		if _, err := New(o); err == nil {
			t.Errorf("unbounded options accepted %+v", o)
		}
	}
	f, err := New(Options{})
	if err != nil || f.options.Timeout != 10*time.Second || f.options.MinInterval != time.Second {
		t.Fatal(err)
	}
}
