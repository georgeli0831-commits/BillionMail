package outreach

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/net/publicsuffix"
)

// The browser sends distinct domains only. This advisory check never talks to
// a mail server, stores addresses or changes a recipient's eligibility.
type AmandaDomainCheckInput struct {
	Domains []string `json:"domains"`
}

type AmandaDomainCheckResult struct {
	Rows []AmandaDomainCheckRow `json:"rows"`
}

type AmandaDomainCheckRow struct {
	Domain string `json:"domain"`
	Status string `json:"status"`
}

type amandaDNS interface {
	LookupMX(context.Context, string) ([]*net.MX, error)
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

var (
	amandaDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	amandaDNSSlots = make(chan struct{}, 3) // Leave one of the four broker slots free for other work.
)

func amandaDomainSyntax(name string) bool {
	if len(name) > 253 || !strings.Contains(name, ".") {
		return false
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if !amandaDNSLabel.MatchString(label) {
			return false
		}
	}
	return strings.Trim(labels[len(labels)-1], "0123456789") != ""
}

func amandaPublicDomain(name string) bool {
	// A local name, an unknown suffix or a reverse lookup zone is never queried.
	tld := name[strings.LastIndexByte(name, '.')+1:]
	_, known := publicsuffix.PublicSuffix(tld)
	return known && tld != "arpa"
}

func AmandaDomainCheck(ctx context.Context, db gdb.DB, actor int64, in AmandaDomainCheckInput) (AmandaDomainCheckResult, error) {
	if actor <= 0 || os.Getenv(amandaOwnerEnv) != strconv.FormatInt(actor, 10) {
		return AmandaDomainCheckResult{}, ErrPaused
	}
	if len(in.Domains) < 1 || len(in.Domains) > 50 {
		return AmandaDomainCheckResult{}, ErrRequest
	}
	seen := make(map[string]bool, len(in.Domains))
	for _, name := range in.Domains {
		if seen[name] || !amandaDomainSyntax(name) {
			return AmandaDomainCheckResult{}, ErrRequest
		}
		seen[name] = true
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Check Amanda's active owner before DNS and release all database locks.
	status, err := AmandaStatusFor(ctx, db, actor, AmandaLookup{})
	if err != nil {
		return AmandaDomainCheckResult{}, safe(err)
	}
	if !status.CanSetLimit {
		return AmandaDomainCheckResult{}, ErrPaused
	}
	resolver, err := amandaDomainResolver()
	if err != nil {
		return AmandaDomainCheckResult{}, ErrUnavailable
	}
	return amandaCheckDomains(ctx, resolver, in.Domains), nil
}

func amandaCheckDomains(ctx context.Context, resolver amandaDNS, domains []string) AmandaDomainCheckResult {
	result := AmandaDomainCheckResult{Rows: make([]AmandaDomainCheckRow, len(domains))}
	var wg sync.WaitGroup
	for i, name := range domains {
		result.Rows[i] = AmandaDomainCheckRow{Domain: name, Status: "unknown"}
		if ctx.Err() != nil || !amandaPublicDomain(name) {
			continue
		}
		select {
		case <-ctx.Done():
			continue
		case amandaDNSSlots <- struct{}{}:
		}
		wg.Add(1)
		go func(row *AmandaDomainCheckRow) {
			defer wg.Done()
			defer func() { <-amandaDNSSlots }()
			child, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			row.Status = amandaMailRoute(child, resolver, row.Domain)
		}(&result.Rows[i])
	}
	wg.Wait()
	return result
}

func amandaDNSMissing(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound && !dns.IsTemporary && !dns.IsTimeout
}

func amandaMailRoute(ctx context.Context, resolver amandaDNS, name string) string {
	// Absolute names prevent the system resolver from appending a search suffix.
	host := name + "."
	mx, err := resolver.LookupMX(ctx, host)
	if ctx.Err() != nil || (err != nil && (!amandaDNSMissing(err) || len(mx) > 0)) {
		return "unknown"
	}
	if len(mx) > 0 {
		// RFC 7505 null MX is one record with preference 0 and exchange ".".
		if len(mx) == 1 && mx[0] != nil && mx[0].Pref == 0 && mx[0].Host == "." {
			return "no_mail"
		}
		for _, record := range mx {
			if record == nil {
				return "unknown"
			}
			target := strings.TrimSuffix(strings.ToLower(record.Host), ".")
			if !amandaDomainSyntax(target) || !amandaPublicDomain(target) {
				return "unknown"
			}
		}
		return "mx"
	}

	// RFC 5321 implicit MX. A/AAAA presence alone does not prove that a mail
	// server runs there. Only definitive negative DNS answers yield no_route.
	ips, err := resolver.LookupNetIP(ctx, "ip", host)
	if ctx.Err() != nil {
		return "unknown"
	}
	if len(ips) == 0 && amandaDNSMissing(err) {
		return "no_route"
	}
	if err != nil || len(ips) == 0 {
		return "unknown"
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
			return "unknown"
		}
	}
	return "fallback"
}
