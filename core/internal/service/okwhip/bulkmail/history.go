package bulkmail

import (
	"context"
	"errors"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/net/idna"
)

const (
	maxHistoryEmails     = 50
	historyCampaignHTTPS = "campaign_https"
	historyCampaignSMTP  = "campaign_smtp"
	historyAPIMail       = "api_mail"
)

type History struct {
	PositiveSend     bool
	AcceptedCount    int64
	PendingOrUnknown bool
	LastSentAt       int64
	Source           string
}

// Positive evidence comes from accepted HTTPS sends, successful API logs or a
// matching campaign SMTP record accepted by the receiving mail server.
// Campaign is_sent=1 is used for both success and failure.
const historyMatchesSQL = outreachMatchesSQL + otherMatchesSQL + groupHistorySQL

const outreachMatchesSQL = `), matches AS (
 SELECT t.recipient, 'outreach' AS source,
   CASE WHEN d.state='accepted' AND d.sent_at>0 THEN d.sent_at ELSE 0 END AS accepted_at
 FROM targets t JOIN okwhip_outreach_deliveries d ON d.email=t.recipient AND d.state<>'rejected'`

const otherMatchesSQL = `
 UNION ALL
	SELECT t.recipient, '` + historyCampaignHTTPS + `' AS source,
		CASE
			WHEN d.state='accepted' AND BTRIM(d.provider_id)<>'' AND d.updated_at>0 THEN d.updated_at
			WHEN r.is_sent=3 AND d.state IS NULL THEN NULL
			ELSE 0
		END AS accepted_at
	FROM targets t
	JOIN recipient_info r ON LOWER(BTRIM(r.recipient, E' \t\n\r\f\013'))=t.recipient
	LEFT JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||r.task_id::text||':'||r.id::text
	UNION ALL
	SELECT t.recipient, '` + historyAPIMail + `' AS source,
		CASE WHEN a.status=2 AND a.send_time>0 THEN a.send_time WHEN a.status=4 THEN NULL ELSE 0 END
	FROM targets t
	JOIN api_mail_logs a ON LOWER(BTRIM(a.recipient, E' \t\n\r\f\013'))=t.recipient
	UNION ALL
	SELECT t.recipient, '` + historyCampaignSMTP + `' AS source, sm.log_time_millis/1000 AS accepted_at
	FROM targets t
	JOIN recipient_info r ON LOWER(BTRIM(r.recipient, E' \t\n\r\f\013'))=t.recipient AND r.message_id<>''
	JOIN mailstat_message_ids m ON m.message_id=r.message_id
	JOIN mailstat_send_mails sm ON sm.postfix_message_id=m.postfix_message_id
		AND LOWER(BTRIM(sm.recipient, E' \t\n\r\f\013'))=t.recipient
	WHERE sm.status='sent' AND sm.dsn LIKE '2.%' AND sm.log_time_millis>=1000
)
SELECT recipient, source, MAX(accepted_at) AS last_sent_at,
	BOOL_OR(accepted_at=0) AS pending_or_unknown`

const groupHistorySQL = `
FROM matches WHERE accepted_at IS NOT NULL GROUP BY recipient, source`

// LookupHistory reports evidence from outreach, retained campaign recipients and API logs.
// Unlinked SMTP records and direct test sends are outside this lookup's scope.
func LookupHistory(ctx context.Context, db gdb.DB, emails []string) (map[string]History, error) {
	return queryHistory(ctx, emails, nil, func(queryCtx context.Context, query string, args ...any) (gdb.Result, error) {
		return db.GetAll(queryCtx, query, args...)
	})
}

func lookupHistoryQuery(ctx context.Context, tx gdb.TX, emails []string) (map[string]History, error) {
	return queryHistory(ctx, emails, nil, func(queryCtx context.Context, query string, args ...any) (gdb.Result, error) {
		return tx.Ctx(queryCtx).GetAll(query, args...)
	})
}

func queryHistory(ctx context.Context, emails, prefix []string, getAll func(context.Context, string, ...any) (gdb.Result, error)) (map[string]History, error) {
	args, aliases, err := historyLookupArgs(emails)
	if err != nil {
		return nil, err
	}
	history := make(map[string]History, len(aliases))
	if len(args) == 0 {
		return history, nil
	}
	query := `WITH targets(recipient) AS (VALUES ` + strings.Repeat("(CAST(? AS TEXT)),", len(args)-1) + "(CAST(? AS TEXT))" + outreachMatchesSQL
	// Only Amanda's authenticated continuation can supply the already accepted
	// references from this proof. Other senders and index lookups omit none.
	if len(prefix) > 0 {
		query += " AND d.reference NOT IN (" + strings.Repeat("?,", len(prefix)-1) + "?)"
		for _, ref := range prefix {
			args = append(args, ref)
		}
	}
	query += otherMatchesSQL + ", COUNT(*) FILTER (WHERE accepted_at>0) AS accepted_count" + groupHistorySQL
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := getAll(lookupCtx, query, args...)
	if err != nil {
		// Driver errors can include bound recipient addresses.
		return nil, errors.New("send history unavailable")
	}
	for _, row := range rows {
		email, found := aliases[row["recipient"].String()]
		if found {
			h := mergeHistory(history[email], row["source"].String(), row["last_sent_at"].Int64(), row["pending_or_unknown"].Bool())
			h.AcceptedCount += row["accepted_count"].Int64()
			history[email] = h
		}
	}
	return history, nil
}

// Compare legacy Unicode domains against their canonical ASCII lookup keys.
// Like the suppression store, this preserves local-part dots and plus tags.
func historyLookupArgs(emails []string) ([]any, map[string]string, error) {
	if len(emails) > maxHistoryEmails {
		return nil, nil, errors.New("too many send-history recipients")
	}
	args := make([]any, 0, len(emails))
	aliases := make(map[string]string, len(emails))
	for _, email := range emails {
		key, err := suppression.Normalize("email", email)
		if err != nil || key != email {
			return nil, nil, errors.New("invalid send-history recipient")
		}
		if _, seen := aliases[key]; seen {
			continue
		}
		args = append(args, key)
		aliases[key] = key
		at := strings.LastIndexByte(key, '@')
		if domain, err := idna.Lookup.ToUnicode(key[at+1:]); err == nil && domain != key[at+1:] {
			alias := key[:at+1] + domain
			args = append(args, alias)
			aliases[alias] = key
		}
	}
	return args, aliases, nil
}

func mergeHistory(existing History, source string, sentAt int64, pending bool) History {
	existing.PendingOrUnknown = existing.PendingOrUnknown || pending
	if sentAt > 0 && (sentAt > existing.LastSentAt || sentAt == existing.LastSentAt && source < existing.Source) {
		existing.PositiveSend = true
		existing.LastSentAt = sentAt
		existing.Source = source
	}
	return existing
}
