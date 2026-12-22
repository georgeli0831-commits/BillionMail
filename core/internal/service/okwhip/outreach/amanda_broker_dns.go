package outreach

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	dns "golang.org/x/net/dns/dnsmessage"
)

// The production core has no DNS egress. Reuse the authenticated web broker,
// with a fixed, credential-free resolver URL. Never dial a recipient MX or
// use a returned address for any connection. No direct fallback in production.
type amandaBrokerDNS struct{ client *http.Client }

func amandaDomainResolver() (amandaDNS, error) {
	if !brokerhttp.Enabled() {
		if os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") == "production-v1" {
			return nil, brokerhttp.ErrBroker
		}
		return &net.Resolver{PreferGo: true, StrictErrors: true}, nil
	}
	client, err := brokerhttp.Client("web", 2*time.Second)
	if err != nil {
		return nil, err
	}
	return amandaBrokerDNS{client: client}, nil
}

var errMailDNS = errors.New("mail routing unavailable")

func (d amandaBrokerDNS) query(ctx context.Context, host string, kind dns.Type) ([]dns.Resource, error) {
	name := strings.TrimSuffix(host, ".")
	if ctx.Err() != nil || d.client == nil || !amandaDomainSyntax(name) || !amandaPublicDomain(name) {
		return nil, errMailDNS
	}
	qname, err := dns.NewName(name + ".")
	if err != nil {
		return nil, errMailDNS
	}
	q := dns.Question{Name: qname, Type: kind, Class: dns.ClassINET}
	message := dns.Message{Header: dns.Header{RecursionDesired: true}, Questions: []dns.Question{q}}
	raw, err := message.Pack()
	if err != nil {
		return nil, errMailDNS
	}
	const endpoint = "https://cloudflare-dns.com/dns-query?dns="
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+base64.RawURLEncoding.EncodeToString(raw), nil)
	if err != nil {
		return nil, errMailDNS
	}
	req.Header.Set("Accept", "application/dns-message")
	client := *d.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, errMailDNS
	}
	defer res.Body.Close()
	ct, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || res.StatusCode != http.StatusOK || ct != "application/dns-message" {
		return nil, errMailDNS
	}
	wire, err := io.ReadAll(io.LimitReader(res.Body, 65536))
	var answer dns.Message
	if err != nil || len(wire) >= 65536 || answer.Unpack(wire) != nil || !answer.Response || answer.Truncated ||
		answer.ID != message.ID || answer.OpCode != 0 || len(answer.Questions) != 1 || answer.Questions[0] != q ||
		(answer.RCode != dns.RCodeSuccess && answer.RCode != dns.RCodeNameError) {
		return nil, errMailDNS
	}
	if len(answer.Answers) == 0 {
		// A refusal, truncated response or unexplained empty packet is not evidence
		// that a domain lacks a mail route. Require a matching negative authority.
		for _, rr := range answer.Authorities {
			zone := strings.ToLower(rr.Header.Name.String())
			if rr.Header.Type == dns.TypeSOA && rr.Header.Class == dns.ClassINET &&
				(qname.String() == zone || strings.HasSuffix(qname.String(), "."+zone)) {
				return nil, &net.DNSError{IsNotFound: true, Name: host, Err: "no records"}
			}
		}
		return nil, errMailDNS
	}
	if answer.RCode != dns.RCodeSuccess || len(answer.Answers) > 64 {
		return nil, errMailDNS
	}
	for _, rr := range answer.Answers {
		if rr.Header.Type != kind || rr.Header.Class != dns.ClassINET || !strings.EqualFold(rr.Header.Name.String(), qname.String()) {
			return nil, errMailDNS
		}
	}
	return answer.Answers, nil
}
func (d amandaBrokerDNS) LookupMX(ctx context.Context, host string) ([]*net.MX, error) {
	records, err := d.query(ctx, host, dns.TypeMX)
	if err != nil {
		return nil, err
	}
	var out []*net.MX
	for _, r := range records {
		value, ok := r.Body.(*dns.MXResource)
		if !ok {
			return nil, errMailDNS
		}
		out = append(out, &net.MX{Host: value.MX.String(), Pref: value.Pref})
	}
	return out, nil
}
func (d amandaBrokerDNS) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if network != "ip" {
		return nil, errMailDNS
	}
	var out []netip.Addr
	for _, kind := range []dns.Type{dns.TypeA, dns.TypeAAAA} {
		records, err := d.query(ctx, host, kind)
		if amandaDNSMissing(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, r := range records {
			switch v := r.Body.(type) {
			case *dns.AResource:
				out = append(out, netip.AddrFrom4(v.A))
			case *dns.AAAAResource:
				out = append(out, netip.AddrFrom16(v.AAAA))
			default:
				return nil, errMailDNS
			}
		}
	}
	if len(out) == 0 {
		return nil, &net.DNSError{IsNotFound: true, Name: host, Err: "no records"}
	}
	return out, nil
}
