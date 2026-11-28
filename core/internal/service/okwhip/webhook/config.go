package webhook

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const enabledEnv = "BILLIONMAIL_OKWHIP_BM2_ENABLED"
const eventsEnv = "BILLIONMAIL_OKWHIP_WEBHOOK_EVENTS"

// Config is deliberately opaque: production cannot replace the guarded sender.
// Its secret is never formatted into errors, logs, API responses or payloads.
type Config struct {
	enabled  bool
	endpoint *url.URL
	secret   []byte
}

type ipResolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

// Enabled accepts the literal opt-in only; off does no other configuration I/O.
func Enabled() bool { return os.Getenv(enabledEnv) == "true" }

// EventEnabled is shared by capture and resolution. Startup validates the list.
func EventEnabled(event string) bool {
	if !Enabled() {
		return false
	}
	events, err := configuredEvents(os.LookupEnv)
	return err == nil && events[event]
}

func configuredEvents(lookup func(string) (string, bool)) (map[string]bool, error) {
	raw, exists := lookup(eventsEnv)
	if !exists {
		raw = "sent,deferred,bounced,unsubscribed"
	}
	result := make(map[string]bool)
	for _, event := range strings.Split(raw, ",") {
		event = strings.TrimSpace(event)
		switch event {
		case "sent", "deferred", "bounced", "unsubscribed":
			result[event] = true
		default:
			return nil, errors.New("BM2: invalid webhook events")
		}
	}
	return result, nil
}

// LoadConfig validates before any parser, job or BM2 worker can start.
func LoadConfig(ctx context.Context) (Config, error) {
	return loadConfig(ctx, os.LookupEnv, net.DefaultResolver)
}

func loadConfig(ctx context.Context, lookup func(string) (string, bool), resolver ipResolver) (Config, error) {
	flag, _ := lookup(enabledEnv)
	if flag != "true" {
		return Config{}, nil
	}
	if _, err := configuredEvents(lookup); err != nil {
		return Config{}, err
	}
	raw, _ := lookup("BILLIONMAIL_OKWHIP_WEBHOOK_URL")
	endpoint, err := parseEndpoint(raw)
	if err != nil {
		return Config{}, err
	}
	secret, _ := lookup("BILLIONMAIL_OKWHIP_WEBHOOK_SECRET")
	if !utf8.ValidString(secret) || len([]byte(secret)) < 32 {
		return Config{}, errors.New("BM2: webhook secret must contain at least 32 UTF-8 bytes")
	}
	if _, err = resolvePublic(ctx, resolver, endpoint.Hostname()); err != nil {
		return Config{}, err
	}
	return Config{enabled: true, endpoint: endpoint, secret: []byte(secret)}, nil
}

func parseEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	invalid := func() (*url.URL, error) { return nil, errors.New("BM2: invalid HTTPS webhook URL") }
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Host == "" || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") {
		return invalid()
	}
	host := u.Hostname()
	if host == "" || strings.Contains(host, "%") || strings.HasSuffix(u.Host, ":") {
		return invalid()
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return invalid()
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicIP(ip) {
			return invalid()
		}
	} else {
		if len(host) > 253 {
			return invalid()
		}
		for _, label := range strings.Split(host, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return invalid()
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
					return invalid()
				}
			}
		}
	}
	return u, nil
}

func resolvePublic(ctx context.Context, resolver ipResolver, host string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var addresses []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addresses = []netip.Addr{ip}
	} else {
		var err error
		addresses, err = resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, errors.New("BM2: webhook DNS resolution failed")
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New("BM2: webhook DNS returned no addresses")
	}
	for i, ip := range addresses {
		if !publicIP(ip) {
			return nil, errors.New("BM2: webhook address denied")
		}
		addresses[i] = ip.Unmap()
	}
	return addresses, nil
}

// IANA special-use space is denied conservatively, including transition ranges.
// IsGlobalUnicast alone includes private and other unsuitable addresses.
var deniedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"), netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.175.48.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2620:4f:8000::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range deniedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
