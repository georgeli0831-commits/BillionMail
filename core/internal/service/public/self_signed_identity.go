package public

import (
	"billionmail-core/internal/service/outboundpolicy"
	"errors"
	"net"
	"os"
	"strings"
)

func currentSelfSignedIdentity() (string, []string, []net.IP, error) {
	hostname := os.Getenv("BILLIONMAIL_HOSTNAME")
	if hostname == "" {
		hostname = MustGetDockerEnv("BILLIONMAIL_HOSTNAME", "")
	}
	return selfSignedIdentity(outboundpolicy.Enabled(), hostname, net.InterfaceAddrs, GetServerIPAndLocalIP)
}

// Console identity is deliberately offline: interface enumeration performs no
// DNS lookup, HTTP request or outbound connection. Mail-enabled discovery keeps
// the original public/local IP behavior, with errors propagated to the caller.
func selfSignedIdentity(mailEnabled bool, hostname string, localAddrs func() ([]net.Addr, error), external func() (string, string, error)) (string, []string, []net.IP, error) {
	if mailEnabled {
		server, local, err := external()
		if err != nil {
			return "", nil, nil, err
		}
		serverIP, localIP := net.ParseIP(server), net.ParseIP(local)
		if serverIP == nil || localIP == nil {
			return "", nil, nil, errors.New("invalid discovered certificate IP address")
		}
		return "Billion-Mail", nil, []net.IP{serverIP, localIP}, nil
	}
	if hostname == "." {
		return "", nil, nil, errors.New("invalid configured certificate hostname")
	}
	hostname = strings.TrimSuffix(strings.ToLower(hostname), ".")
	if hostname == "" {
		hostname = "localhost"
	}
	dnsNames := []string{"localhost"}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if ip := net.ParseIP(hostname); ip != nil {
		if ip.IsUnspecified() || ip.IsMulticast() {
			return "", nil, nil, errors.New("invalid configured certificate IP address")
		}
		ips = append(ips, ip)
	} else {
		if len(hostname) > 253 || !IsValidHostname(hostname) {
			return "", nil, nil, errors.New("invalid configured certificate hostname")
		}
		if hostname != "localhost" {
			dnsNames = append(dnsNames, hostname)
		}
	}
	// Loopback SANs remain usable even if interface enumeration is restricted.
	addresses, _ := localAddrs()
	for _, address := range addresses {
		var ip net.IP
		switch value := address.(type) {
		case *net.IPNet:
			ip = value.IP
		case *net.IPAddr:
			ip = value.IP
		}
		if ip != nil && !ip.IsUnspecified() && !ip.IsMulticast() {
			ips = append(ips, ip)
		}
	}
	unique, seen := make([]net.IP, 0, len(ips)), make(map[string]bool)
	for _, ip := range ips {
		if !seen[ip.String()] {
			unique = append(unique, ip)
			seen[ip.String()] = true
		}
	}
	return hostname, dnsNames, unique, nil
}
