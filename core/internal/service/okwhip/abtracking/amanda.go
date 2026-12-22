package abtracking

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gogf/gf/v2/database/gdb"
)

// Only wrap public product, company and contact pages and the same phone-link
// format as the editor. In particular no arbitrary URL, userinfo, port,
// encoded path, redirect parameter or administrative/opt-out route.
var (
	amandaSite = regexp.MustCompile(`^https://(www\.)?okwhipwholesale\.com(/((products|guides)(/[a-z0-9-]+)?|about|compliance|documents|faq|quote|trade-shows|wholesale)/?|/)?(#[a-zA-Z0-9_-]+)?$`)
	amandaWA   = regexp.MustCompile(`^https://wa\.me/[1-9][0-9]{7,14}(\?text=[A-Za-z0-9_.!~*'()%-]+)?$`)
)

// AllowedAmandaTarget is checked both at issuance and again at redirect.
func AllowedAmandaTarget(target string) bool {
	if len(target) > 1024 || strings.Contains(strings.ToLower(target), "unsubscribe") {
		return false
	}
	if amandaSite.MatchString(target) {
		return true
	}
	if !amandaWA.MatchString(target) {
		return false
	}
	s, err := url.PathUnescape(target)
	return err == nil && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// IssueAmanda binds a random opaque token to one reviewed delivery in the
// reservation transaction. Never use the email, message ID or unsubscribe
// secret as a public identifier. The plaintext token only goes on the wire.
func IssueAmanda(ctx context.Context, tx gdb.TX, reference string, slot int, label, target string, now time.Time) (string, error) {
	if tx == nil || reference == "" || slot < -1 || slot > 15 || now.Unix() <= 0 ||
		!utf8.ValidString(label) || utf8.RuneCountInString(label) > 120 || strings.IndexFunc(label, unicode.IsControl) >= 0 ||
		(slot == -1 && target != "") || (slot >= 0 && !AllowedAmandaTarget(target)) {
		return "", errUnavailable
	}
	token, err := newToken()
	if err != nil {
		return "", errUnavailable
	}
	row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_tracking
 (token_hash,reference,slot,label,target,issued_at)
 SELECT ?,reference,?,?,?,? FROM okwhip_outreach_deliveries
 WHERE reference=? AND state='sending' AND evidence->>'amanda_review_id' IS NOT NULL
 AND evidence->>'confirmed'='true' AND evidence->>'batch_reviewed'='true'
 RETURNING slot`, tokenHash(token), slot, label, target, now.Unix(), reference)
	if err != nil || row.IsEmpty() {
		return "", errUnavailable
	}
	return token, nil
}

// No user agent or IP is stored. An unflagged load is still only a signal:
// caching, forwarding and anonymous image proxies can obscure human action.
func automaticRequest(r *http.Request) bool {
	if r.Method == http.MethodHead {
		return true
	}
	for _, header := range []string{"Sec-Purpose", "Purpose", "X-Purpose", "X-Moz"} {
		for _, value := range r.Header.Values(header) {
			value = strings.ToLower(value)
			if strings.Contains(value, "prefetch") || strings.Contains(value, "preview") || strings.Contains(value, "prerender") {
				return true
			}
		}
	}
	ua := strings.ToLower(strings.TrimSpace(r.UserAgent()))
	if ua == "" || ua == "mozilla/5.0" {
		return true
	}
	for _, marker := range []string{"bot", "crawl", "spider", "scanner", "prefetch", "preview", "safelinks", "safebrowsing",
		"proofpoint", "mimecast", "barracuda", "urlscan", "facebookexternalhit", "headlesschrome", "curl/", "wget/", "python-requests", "go-http-client"} {
		if strings.Contains(ua, marker) {
			return true
		}
	}
	return false
}

// AmandaHandler uses the same public path and log protection as the inbox
// A/B test, but a distinct query key, token table and eligibility policy.
func AmandaHandler(db gdb.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trackingHeaders(w)
		token := rawToken(r.URL.RawQuery, "m=")
		if token == "" || !PublicRequest(r.Method, r.URL.Path) || r.URL.RawPath != "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		hash := tokenHash(token)
		row, err := db.GetOne(ctx, `SELECT slot,target FROM okwhip_amanda_tracking WHERE token_hash=?`, hash)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if row.IsEmpty() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		target := row["target"].String()
		pixel := row["slot"].Int() == -1
		if (pixel && target != "") || (!pixel && !AllowedAmandaTarget(target)) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// A write failure or expired analytics window must not break the
		// recipient's link. No redirect is ever taken from request parameters.
		writeCtx, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		defer stop()
		_ = recordAmanda(writeCtx, db, hash, automaticRequest(r), time.Now())
		if !pixel {
			w.Header().Set("Location", target)
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if r.Method != http.MethodHead {
			_, _ = w.Write(transparentPixel)
		}
	})
}

// Aggregate in-place. PostgreSQL rechecks the time predicate after concurrent
// updates, merging refreshes of one pixel/button in a rolling 60-second window.
// Automated probes cannot advance the genuine signal's timestamp.
func recordAmanda(ctx context.Context, db gdb.DB, hash string, automated bool, now time.Time) error {
	const eligible = ` FROM okwhip_outreach_deliveries d
 WHERE t.token_hash=? AND t.reference=d.reference AND d.state='accepted'
 AND d.sent_at>0 AND d.sent_at<=? AND t.issued_at<=? AND t.issued_at>?`
	stamp, cutoff := now.Unix(), now.Add(-lifetime).Unix()
	if automated {
		_, err := db.Exec(ctx, "UPDATE okwhip_amanda_tracking t SET automated=t.automated+1"+eligible,
			hash, stamp, stamp, cutoff)
		return err
	}
	_, err := db.Exec(ctx, `UPDATE okwhip_amanda_tracking t SET hits=t.hits+1,
 first_seen_at=CASE WHEN t.hits=0 THEN ? ELSE t.first_seen_at END, last_seen_at=?`+eligible+
		" AND (t.hits=0 OR t.last_seen_at<=?)", stamp, stamp, hash, stamp, stamp, cutoff, stamp-60)
	return err
}
