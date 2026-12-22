// Package abtracking handles separate inbox A/B and Amanda engagement signals.
// Neither flow accepts a redirect destination from the public request.
package abtracking

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	PublicPath   = "/api/okwhip/ab-tracking"
	WholesaleURL = "https://okwhipwholesale.com/wholesale"
	tokenLength  = 43
	lifetime     = 30 * 24 * time.Hour
)

var errUnavailable = errors.New("inbox A/B tracking unavailable")

func SchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_inbox_ab_tracking (
 token_hash CHAR(64) PRIMARY KEY, task_id BIGINT NOT NULL, recipient_id BIGINT NOT NULL,
 event TEXT NOT NULL CHECK(event IN ('open','click')), issued_at BIGINT NOT NULL,
 expires_at BIGINT NOT NULL, first_seen_at BIGINT NOT NULL DEFAULT 0)`,
		`CREATE INDEX IF NOT EXISTS okwhip_inbox_ab_tracking_task ON okwhip_inbox_ab_tracking(task_id,event,recipient_id) WHERE first_seen_at>0`}
}

type Links struct {
	Open  string
	Click string
}

// Issue takes the origin from the independently validated link issued by U2.
// Only variant B's persisted recipient can get an open and click token. Tokens
// from an earlier build of the same dispatch remain valid because recovery may
// replay the original frozen provider bytes.
func Issue(ctx context.Context, db gdb.DB, unsubscribeLink string, taskID, recipientID int64) (Links, error) {
	u, err := url.Parse(unsubscribeLink)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != unsubscribe.PublicPath || db == nil || taskID < 1 || recipientID < 1 {
		return Links{}, errUnavailable
	}
	origin := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: PublicPath}
	open, err := newToken()
	if err != nil {
		return Links{}, errUnavailable
	}
	click, err := newToken()
	if err != nil {
		return Links{}, errUnavailable
	}
	now := time.Now()
	result, err := db.Exec(ctx, `INSERT INTO okwhip_inbox_ab_tracking
 (token_hash,task_id,recipient_id,event,issued_at,expires_at)
 SELECT v.token_hash,r.task_id,r.recipient_id,v.event,?,?
 FROM okwhip_bulk_ab_recipients r CROSS JOIN
 (VALUES (?::text,'open'::text),(?::text,'click'::text)) AS v(token_hash,event)
 WHERE r.task_id=? AND r.recipient_id=? AND r.variant='B'`,
		now.Unix(), now.Add(lifetime).Unix(), tokenHash(open), tokenHash(click), taskID, recipientID)
	if err != nil {
		return Links{}, errUnavailable
	}
	n, err := result.RowsAffected()
	if err != nil || n != 2 {
		return Links{}, errUnavailable
	}
	prefix := origin.String() + "?token="
	return Links{Open: prefix + open, Click: prefix + click}, nil
}

func newToken() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}

func tokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func requestToken(query string) string {
	return rawToken(query, "token=")
}

func rawToken(query, prefix string) string {
	if len(query) != len(prefix)+tokenLength || !strings.HasPrefix(query, prefix) {
		return ""
	}
	token := query[len(prefix):]
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil || len(raw) != 32 {
		return ""
	}
	return token
}

func trackingEvent(ctx context.Context, db gdb.DB, token string, now time.Time) (string, error) {
	// The provider can inspect the rendered email before its HTTP response has
	// returned. Accept a request for that issued token while dispatch is in flight,
	// but never for a merely reserved or definitively rejected dispatch.
	row, err := db.GetOne(ctx, `WITH eligible AS MATERIALIZED (
 SELECT t.token_hash,t.event FROM okwhip_inbox_ab_tracking t
 JOIN okwhip_bulk_ab_recipients r ON r.task_id=t.task_id AND r.recipient_id=t.recipient_id AND r.variant='B'
 JOIN okwhip_mail_https_dispatch d ON d.dispatch_key=CONCAT('campaign:',t.task_id,':',t.recipient_id)
 WHERE t.token_hash=? AND t.expires_at>? AND d.state IN ('sending','unknown','accepted')
 ), first_event AS (
 UPDATE okwhip_inbox_ab_tracking t SET first_seen_at=? FROM eligible e
 WHERE t.token_hash=e.token_hash AND t.first_seen_at=0 RETURNING t.token_hash
 ) SELECT event FROM eligible`, tokenHash(token), now.Unix(), now.Unix())
	if err != nil {
		return "", fmt.Errorf("record inbox A/B tracking: %w", err)
	}
	return row["event"].String(), nil
}
