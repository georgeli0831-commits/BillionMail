package webhook

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

type resolverFunc func(context.Context, string, string) ([]netip.Addr, error)

func (f resolverFunc) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	return f(ctx, network, host)
}
func publicResolver() ipResolver {
	return resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
}
func testEnvironment() map[string]string {
	return map[string]string{enabledEnv: "true", "BILLIONMAIL_OKWHIP_WEBHOOK_URL": "https://callback.example.invalid/event?opaque=value", "BILLIONMAIL_OKWHIP_WEBHOOK_SECRET": strings.Repeat("s", 32)}
}
func mapLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { value, ok := values[key]; return value, ok }
}

func TestBM2ConfigOffDoesNoOtherIO(t *testing.T) {
	for _, flag := range []string{"", "TRUE", "1", "false"} {
		calls := 0
		cfg, err := loadConfig(context.Background(), func(key string) (string, bool) {
			calls++
			if key != enabledEnv {
				t.Fatalf("off read %s", key)
			}
			return flag, true
		}, resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) { t.Fatal("off DNS"); return nil, nil }))
		if err != nil || cfg.enabled || calls != 1 {
			t.Fatalf("flag %q cfg=%v calls=%d err=%v", flag, cfg.enabled, calls, err)
		}
		t.Setenv(enabledEnv, flag)
		if Enabled() || EventEnabled("sent") {
			t.Fatal("nonliteral opt-in")
		}
	}
}

func TestBM2ConfigValidationAndSecretBytes(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"missing URL", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", ""},
		{"HTTP", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "http://callback.example.invalid"},
		{"userinfo", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://user:password@callback.example.invalid"},
		{"fragment", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://callback.example.invalid/#fragment"},
		{"empty fragment", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://callback.example.invalid/#"},
		{"private literal", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://127.0.0.1/event"},
		{"mapped private literal", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://[::ffff:169.254.169.254]/event"},
		{"zone", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://[fe80::1%25en0]/"},
		{"empty port", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://callback.example.invalid:"},
		{"bad port", "BILLIONMAIL_OKWHIP_WEBHOOK_URL", "https://callback.example.invalid:65536"},
		{"missing secret", "BILLIONMAIL_OKWHIP_WEBHOOK_SECRET", ""},
		{"short secret", "BILLIONMAIL_OKWHIP_WEBHOOK_SECRET", strings.Repeat("x", 31)},
		{"empty events", eventsEnv, ""}, {"unknown event", eventsEnv, "sent,opened"},
		{"reserved event", eventsEnv, "complained"}, {"empty entry", eventsEnv, "sent,"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := testEnvironment()
			values[tc.key] = tc.value
			_, err := loadConfig(context.Background(), mapLookup(values), publicResolver())
			if err == nil {
				t.Fatal("accepted invalid config")
			}
			if strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), "opaque") {
				t.Fatal("unsafe error")
			}
		})
	}
	values := testEnvironment()
	values["BILLIONMAIL_OKWHIP_WEBHOOK_SECRET"] = strings.Repeat("é", 16)
	cfg, err := loadConfig(context.Background(), mapLookup(values), publicResolver())
	if err != nil || len(cfg.secret) != 32 {
		t.Fatalf("UTF-8 bytes: %v", err)
	}
	for _, event := range []string{"sent", "deferred", "bounced", "unsubscribed"} {
		t.Setenv(enabledEnv, "true")
		t.Setenv(eventsEnv, "sent,deferred,bounced,unsubscribed")
		if !EventEnabled(event) {
			t.Fatal(event)
		}
	}
}

func TestBM2RejectsAllNonPublicAddressesAndMixedDNS(t *testing.T) {
	for _, address := range []string{"0.1.2.3", "10.0.0.1", "100.100.100.200", "127.0.0.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "192.0.0.8", "192.0.2.1", "198.19.1.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "255.255.255.255", "168.63.129.16", "::", "::1", "fe80::1", "fc00::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "2001:db8::1", "2002:7f00:1::", "64:ff9b::a00:1", "3fff::1"} {
		t.Run(address, func(t *testing.T) {
			if publicIP(netip.MustParseAddr(address)) {
				t.Fatal("accepted")
			}
			mixed := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(address)}, nil
			})
			_, err := loadConfig(context.Background(), mapLookup(testEnvironment()), mixed)
			if err == nil {
				t.Fatal("mixed DNS accepted")
			}
		})
	}
	for _, address := range []string{"8.8.8.8", "::ffff:8.8.8.8", "2606:4700:4700::1111"} {
		if !publicIP(netip.MustParseAddr(address)) {
			t.Fatal(address)
		}
	}
}
