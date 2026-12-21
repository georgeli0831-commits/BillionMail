package bulkmail

import (
	"context"
	"strings"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

// A single owner selection may span up to twenty unchanged 50-row snapshots.
const MaxAmandaRecipients = 20 * maxManualRecipients

// DirectReviewTx loads the caller's immutable sheet/manual review. Sourcing
// batches have separate ownership and exclusion rules and are not accepted.
func DirectReviewTx(ctx context.Context, tx gdb.TX, actor, id int64) (Review, error) {
	row, err := tx.Ctx(ctx).GetOne("SELECT "+reviewColumns+" FROM okwhip_bulk_mail_reviews WHERE id=? AND created_by=? AND batch_id IS NULL AND status='pending_review' FOR SHARE", id, actor)
	if err != nil {
		return Review{}, err
	}
	r, err := reviewFromRow(row)
	if err != nil || r.ID != id || r.CreatedBy != actor || r.RecipientCount != len(r.Snapshot.Rows) {
		return Review{}, ErrReviewNotFound
	}
	return r, nil
}

// AmandaReviewRecipient is specific to owner-reviewed direct mail. The shared
// preview must keep its original assessment for all other sending channels.
func AmandaReviewRecipient(row PreviewRow) bool {
	if len(row.CompanyIDs) != 0 {
		return false
	}
	if row.Status == StatusAlreadySent {
		switch row.HistorySource {
		case "outreach", historyCampaignHTTPS, historyCampaignSMTP, historyAPIMail:
			return row.Reason == "positive_send_evidence" && row.LastSentAt > 0
		}
		return false
	}
	if row.LastSentAt != 0 || row.HistorySource != "" {
		return false
	}
	return row.Status == StatusEligible && row.Reason == "opt_in_without_matching_send" ||
		row.Status == StatusReview && row.Reason == "missing_email_opt_in"
}

func amandaSelection(r Review, addresses []string) ([]string, error) {
	if r.BatchID != 0 || r.Snapshot.BatchID != 0 || r.Campaign != nil || len(addresses) == 0 ||
		len(addresses) > len(r.Snapshot.Rows) || len(r.Snapshot.Rows) > MaxAmandaRecipients {
		return nil, ErrCampaignChanged
	}
	allowed := make(map[string]string, len(r.Snapshot.Rows))
	for _, row := range r.Snapshot.Rows {
		if _, duplicate := allowed[row.Email]; duplicate || !AmandaReviewRecipient(row) {
			// Do not let a second snapshot override an earlier block or
			// change which casing of the delivery address was approved.
			allowed[row.Email] = ""
		} else {
			allowed[row.Email] = row.DeliveryAddress
		}
	}
	emails := make([]string, 0, len(addresses))
	for _, address := range addresses {
		email, err := suppression.Normalize("email", address)
		if err != nil || address == "" || allowed[email] != address {
			return nil, ErrCampaignChanged
		}
		delete(allowed, email)
		emails = append(emails, email)
	}
	return emails, nil
}

// DraftHistoryTx refreshes saved lists without filtering out any of the
// original addresses or changing the operator's edits. Not a send approval.
func DraftHistoryTx(ctx context.Context, tx gdb.TX, emails []string) ([]History, error) {
	history := make([]History, len(emails))
	for i := 0; i < len(emails); i += maxHistoryEmails {
		part := emails[i:min(i+maxHistoryEmails, len(emails))]
		known, err := lookupHistoryQuery(ctx, tx, part)
		if err != nil {
			return nil, err
		}
		for j, email := range part {
			history[i+j] = known[email]
		}
	}
	return history, nil
}

// CheckDirectHistoryTx returns the history the owner is reviewing, excluding
// only this batch's accepted prefix. The caller must verify every prefix
// reference against its signed position, exact recipient and accepted receipt.
func CheckDirectHistoryTx(ctx context.Context, tx gdb.TX, r Review, addresses, prefix []string) ([]string, []History, error) {
	if len(prefix) >= len(addresses) || tx == nil || !suppression.Enabled() {
		return nil, nil, ErrCampaignChanged
	}
	emails, err := amandaSelection(r, addresses)
	if err != nil {
		return nil, nil, err
	}
	history := make([]History, len(emails))
	for i := 0; i < len(emails); i += maxHistoryEmails {
		end := min(i+maxHistoryEmails, len(emails))
		prior := prefix[min(i, len(prefix)):min(end, len(prefix))]
		group := emails[i:end]
		known, err := queryHistory(ctx, group, prior, func(queryCtx context.Context, query string, args ...any) (gdb.Result, error) {
			return tx.Ctx(queryCtx).GetAll(query, args...)
		})
		if err != nil {
			return nil, nil, err
		}
		for n, email := range group {
			h := known[email]
			if h.PendingOrUnknown || h.PositiveSend != (h.AcceptedCount > 0) {
				return nil, nil, ErrCampaignChanged
			}
			history[i+n] = h
		}
		if len(group) > len(prior) {
			if err := checkAmandaGroup(ctx, tx, group[len(prior):], known); err != nil {
				return nil, nil, err
			}
		}
	}
	return emails, history, nil
}

// CheckAmandaReplyTx is for an already verified inbound thread and its exact
// correspondent. A prior accepted delivery is expected for such a reply.
func CheckAmandaReplyTx(ctx context.Context, tx gdb.TX, email string) error {
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return ErrCampaignChanged
	}
	return checkAmandaGroup(ctx, tx, []string{key}, nil)
}

func checkAmandaGroup(ctx context.Context, tx gdb.TX, emails []string, reviewed map[string]History) error {
	replying := reviewed == nil
	// LookupConsentTx acquires the shared suppression lock before reading.
	// A missing row is allowed. A withdrawal or unavailable lookup never is.
	consents, err := LookupConsentTx(ctx, tx, emails)
	if err != nil {
		return err
	}
	for _, consent := range consents {
		if !consent.Granted() {
			return ErrCampaignChanged
		}
	}
	if err := verifyManualSources(ctx, tx, emails); err != nil {
		return err
	}
	if replying {
		history, err := lookupHistoryQuery(ctx, tx, emails)
		if err != nil {
			return err
		}
		for _, email := range emails {
			if history[email].PendingOrUnknown {
				return ErrCampaignChanged
			}
		}
	}

	// Match GuardTx's exact email and domain-suffix rules in one query per
	// group. Also honor historical complaints and opt-outs after removal of
	// a suppression entry. Include IDN aliases for legacy receipt matches.
	targets, aliases, err := historyLookupArgs(emails)
	if err != nil {
		return err
	}
	// Temporary failures only disqualify the latest accepted attempt. An
	// earlier soft bounce never creates a lasting suppression or blocks replies.
	args := make([]any, 0, 2*len(targets)+1)
	for _, target := range targets {
		args = append(args, target, reviewed[aliases[target.(string)]].LastSentAt)
	}
	const pair = "(CAST(? AS TEXT),CAST(? AS BIGINT))"
	values := strings.Repeat(pair+",", len(targets)-1) + pair
	row, err := tx.Ctx(ctx).GetOne(`WITH targets(email,last_at) AS (VALUES `+values+`)
 SELECT 1 FROM targets t JOIN okwhip_suppressions s
 ON (s.kind='email' AND s.value=t.email) OR (s.kind='domain' AND
   (s.value=split_part(t.email,'@',2) OR right(split_part(t.email,'@',2),length(s.value)+1)='.'||s.value))
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_bulk_campaign_recipients c ON c.email=t.email
 WHERE CAST(? AS BOOLEAN) OR NOT EXISTS (
   SELECT 1 FROM recipient_info r JOIN okwhip_mail_https_dispatch d
     ON d.dispatch_key='campaign:'||r.task_id::text||':'||r.id::text
   WHERE r.id=c.recipient_id AND r.task_id=c.task_id AND LOWER(BTRIM(r.recipient,E' \t\n\r\f\013'))=t.email
     AND d.state='accepted' AND BTRIM(d.provider_id)<>'' AND d.updated_at>0)
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_unsubscribe_tokens u ON u.recipient=t.email
 JOIN okwhip_unsubscribe_audit a ON a.token_id=u.id
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_outreach_deliveries d ON d.email=t.email
 JOIN okwhip_mail_feedback f ON f.line='outreach' AND f.reference=d.reference
 WHERE f.kind IN ('complaint','unsubscribe','hard_bounce')
 OR (f.kind IN ('soft_bounce','policy_rejection') AND t.last_at>0 AND d.state='accepted' AND d.sent_at=t.last_at
   AND NOT EXISTS (SELECT 1 FROM okwhip_outreach_deliveries newer WHERE newer.email=d.email
     AND newer.state='accepted' AND newer.sent_at=d.sent_at AND newer.id>d.id))
 UNION ALL
 SELECT 1 FROM targets t JOIN recipient_info r ON LOWER(BTRIM(r.recipient,E' \t\n\r\f\013'))=t.email
 JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||r.task_id::text||':'||r.id::text
 JOIN okwhip_mail_feedback f ON f.line='resend' AND f.reference=d.provider_id
 WHERE f.kind IN ('complaint','unsubscribe','hard_bounce')
 OR (f.kind IN ('soft_bounce','policy_rejection') AND t.last_at>0 AND d.state='accepted'
    AND d.updated_at=t.last_at)
 LIMIT 1`, append(args, replying)...)
	if err != nil || !row.IsEmpty() {
		return ErrCampaignChanged
	}
	return nil
}
