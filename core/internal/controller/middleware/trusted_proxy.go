package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/gogf/gf/v2/net/ghttp"
)

// TrustedProxyEnv names the exact connector addresses allowed to state the
// client address. Unset keeps the original behaviour of every local profile.
const TrustedProxyEnv = "BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS"

// Headers that GoFrame's GetClientIp and public.GetClientIpFromRequest trust.
// Behind a public tunnel any visitor can set them, which would let a visitor
// pick the key of the login retry counter and the IP whitelist decision.
var spoofableClientIPHeaders = []string{
	"X-Forwarded-For",
	"Proxy-Client-IP",
	"WL-Proxy-Client-IP",
	"HTTP_CLIENT_IP",
	"HTTP_X_FORWARDED_FOR",
	"X-Real-IP",
}

// ParseTrustedProxies parses a comma-separated list of exact IP addresses.
// Prefixes, names, zones and duplicates are refused so that a typo cannot
// widen trust.
func ParseTrustedProxies(raw string) (map[netip.Addr]struct{}, error) {
	trusted := map[netip.Addr]struct{}{}
	if strings.TrimSpace(raw) == "" {
		return trusted, nil
	}
	for _, part := range strings.Split(raw, ",") {
		addr, err := netip.ParseAddr(strings.TrimSpace(part))
		if err != nil || addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
			return nil, fmt.Errorf("%s must list exact IP addresses", TrustedProxyEnv)
		}
		addr = addr.Unmap()
		if _, exists := trusted[addr]; exists {
			return nil, fmt.Errorf("%s lists an address twice", TrustedProxyEnv)
		}
		trusted[addr] = struct{}{}
	}
	return trusted, nil
}

// TrustedProxy returns a middleware that, when trust is configured, replaces
// every client-address header with the value the connector vouches for
// (Cf-Connecting-IP), and removes them for any other peer so the socket
// address is used. With no configured proxies it does nothing.
func TrustedProxy(trusted map[netip.Addr]struct{}) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		if len(trusted) > 0 {
			NormalizeClientIP(r.Request.Header, r.Request.RemoteAddr, trusted)
		}
		r.Middleware.Next()
	}
}

// NormalizeClientIP is the pure header rewrite used by TrustedProxy.
func NormalizeClientIP(header map[string][]string, remoteAddr string, trusted map[netip.Addr]struct{}) {
	h := headerView(header)
	vouched := h.get("Cf-Connecting-Ip")
	for _, name := range spoofableClientIPHeaders {
		h.del(name)
	}
	if !peerTrusted(remoteAddr, trusted) {
		h.del("Cf-Connecting-Ip")
		return
	}
	client, err := netip.ParseAddr(strings.TrimSpace(vouched))
	if err != nil || client.Zone() != "" {
		return
	}
	value := client.Unmap().String()
	h.set("X-Forwarded-For", value)
	h.set("X-Real-IP", value)
}

func peerTrusted(remoteAddr string, trusted map[netip.Addr]struct{}) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	_, ok := trusted[peer.Unmap()]
	return ok
}

type headerView map[string][]string

// get returns the value only when exactly one is present in any spelling;
// a repeated header is ambiguous and is ignored.
func (h headerView) get(name string) string {
	var found []string
	for key, values := range h {
		if strings.EqualFold(key, name) {
			found = append(found, values...)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// del removes every spelling, including non-canonical keys a client could
// smuggle through a hand-built request.
func (h headerView) del(name string) {
	for key := range h {
		if strings.EqualFold(key, name) {
			delete(h, key)
		}
	}
}

func (h headerView) set(name, value string) {
	h.del(name)
	h[http.CanonicalHeaderKey(name)] = []string{value}
}
