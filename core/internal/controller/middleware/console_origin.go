package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"billionmail-core/internal/service/brokerhttp"

	"github.com/gogf/gf/v2/net/ghttp"
)

// DeployProfileEnv selects the host/origin policy of the functional build.
// Unset keeps the strict loopback policy of the local profile; only the exact
// production profile value enables the public HTTPS console host.
const (
	DeployProfileEnv  = "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE"
	ProductionProfile = "production-v1"
)

// OriginPolicy decides which Host/Origin pairs the functional build serves.
type OriginPolicy struct {
	production bool
	host       string
	trusted    map[netip.Addr]struct{}
}

// NewOriginPolicy fails startup on any partial or ambiguous production setup
// instead of silently falling back to a looser rule.
func NewOriginPolicy(trusted map[netip.Addr]struct{}) (OriginPolicy, error) {
	profile := os.Getenv(DeployProfileEnv)
	if profile == "" {
		return OriginPolicy{}, nil
	}
	if profile != ProductionProfile {
		return OriginPolicy{}, fmt.Errorf("%s must be unset or %s", DeployProfileEnv, ProductionProfile)
	}
	if len(trusted) == 0 {
		return OriginPolicy{}, fmt.Errorf("production profile requires %s", TrustedProxyEnv)
	}
	raw := strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_PUBLIC_URL"))
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" || u.Hostname() != strings.ToLower(u.Hostname()) {
		return OriginPolicy{}, fmt.Errorf("production profile requires BILLIONMAIL_OKWHIP_PUBLIC_URL=https://<exact lowercase host>")
	}
	if net.ParseIP(u.Hostname()) != nil {
		return OriginPolicy{}, fmt.Errorf("production console host must be a name, not an address")
	}
	return OriginPolicy{production: true, host: u.Hostname(), trusted: trusted}, nil
}

// Hook is the global before-serve check of the functional build; cmd.go
// registers exactly this so tests exercise the same request chain.
func (p OriginPolicy) Hook(r *ghttp.Request) {
	if brokerhttp.Enabled() && !p.Allowed(r.Host, r.Header.Get("Origin"), r.RemoteAddr) {
		r.Response.WriteStatusExit(http.StatusForbidden)
	}
}

// Allowed is evaluated before every request of the functional build.
func (p OriginPolicy) Allowed(host, origin, remoteAddr string) bool {
	if !p.production {
		return brokerhttp.LocalOrigin(host, origin)
	}
	peer, ok := peerAddr(remoteAddr)
	if !ok {
		return false
	}
	// The container health check runs inside the shared namespace.
	if peer.IsLoopback() {
		return origin == "" && (host == "127.0.0.1:80" || host == "127.0.0.1" || host == "localhost:80")
	}
	// Everything else must arrive through the connector for the exact host.
	if _, trusted := p.trusted[peer]; !trusted {
		return false
	}
	if host != p.host && host != p.host+":443" {
		return false
	}
	return origin == "" || origin == "https://"+p.host
}

func peerAddr(remoteAddr string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
