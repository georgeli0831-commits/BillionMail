// Okwhip modification, 2026-11-29: opaque opt-out tokens and public acceptance.
package unsubscribe

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const PublicOriginEnv = "BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN"
const PublicPath = "/api/okwhip/unsubscribe"

// Enabled controls issuance only. Issued links remain usable after it is disabled.
func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_U2_ENABLED") == "true" }

// AllowManualAcceptance retains the original exact-email form in the local
// profile. A deployed profile requires a recipient-bound link even when
// issuance is disabled.
func AllowManualAcceptance() bool { return os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") == "" }

func ValidateConfig() error {
	if !Enabled() {
		return nil
	}
	if os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true" {
		return errors.New("U2 requires U1 and BM4 enabled")
	}
	_, err := trustedOrigin()
	return err
}

func trustedOrigin() (string, error) {
	raw := os.Getenv(PublicOriginEnv)
	u, err := url.Parse(raw)
	invalid := func() (string, error) { return "", &ValidationError{"U2 requires a trusted HTTPS public origin"} }
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || (u.Path != "" && u.Path != "/") {
		return invalid()
	}
	host := u.Hostname()
	if host == "" || strings.HasSuffix(u.Host, ":") || strings.Contains(host, "%") {
		return invalid()
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return invalid()
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return invalid()
		}
	} else {
		if len(host) > 253 || !strings.Contains(host, ".") {
			return invalid()
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return invalid()
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
					return invalid()
				}
			}
		}
	}
	return "https://" + u.Host, nil
}
