package brokerhttp

import (
	"net/url"
	"os"
	"strconv"
)

// LocalOrigin is only used by the independent loopback-published profile.
// Public/console deployments retain their existing host policy unchanged.
func LocalOrigin(host, origin string) bool {
	port := os.Getenv("BILLIONMAIL_LOCAL_UI_PORT")
	if port == "" {
		port = "4361"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1024 || n > 65535 {
		return false
	}
	allowed := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true, "[::1]:" + port: true}
	// Exact health-check origins are internal to the shared guard namespace.
	if origin == "" && (host == "127.0.0.1:80" || host == "127.0.0.1" || host == "localhost:80") {
		return true
	}
	if !allowed[host] {
		return false
	}
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "http" && allowed[u.Host] && u.Host == host && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == ""
}
