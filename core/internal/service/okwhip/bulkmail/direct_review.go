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
	if len(row.CompanyIDs) != 0 || row.LastSentAt != 0 || row.HistorySource != "" {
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

// A signed selection may be a subset, in the user's chosen order. Only the
// unsubmitted suffix is checked for send history; already accepted items
// must be verified against the exact preview sequence by the caller.
func CheckDirectRecipientsTx(ctx context.Context, tx gdb.TX, r Review, addresses []string, start int) ([]string, error) {
	if start < 0 || start >= len(addresses) || tx == nil || !suppression.Enabled() {
		return nil, ErrCampaignChanged
	}
	emails, err := amandaSelection(r, addresses)
	if err != nil {
		return nil, err
	}
	for i := start; i < len(emails); i += maxHistoryEmails {
		if err := checkAmandaGroup(ctx, tx, emails[i:min(i+maxHistoryEmails, len(emails))], false); err != nil {
			return nil, err
		}
	}
	return emails, nil
}

// CheckAmandaReplyTx is for an already verified inbound thread and its exact
// correspondent. A prior accepted delivery is expected for such a reply.
func CheckAmandaReplyTx(ctx context.Context, tx gdb.TX, email string) error {
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return ErrCampaignChanged
	}
	return checkAmandaGroup(ctx, tx, []string{key}, true)
}

func checkAmandaGroup(ctx context.Context, tx gdb.TX, emails []string, replying bool) error {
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
	history, err := lookupHistoryQuery(ctx, tx, emails)
	if err != nil {
		return err
	}
	for _, email := range emails {
		if history[email].PendingOrUnknown || (history[email].PositiveSend && !replying) {
			return ErrCampaignChanged
		}
	}

	// Match GuardTx's exact email and domain-suffix rules in one query per
	// group. Also honor historical complaints and opt-outs after removal of
	// a suppression entry. Include IDN aliases for legacy receipt matches.
	args, _, err := historyLookupArgs(emails)
	if err != nil {
		return err
	}
	values := strings.Repeat("(CAST(? AS TEXT)),", len(args)-1) + "(CAST(? AS TEXT))"
	row, err := tx.Ctx(ctx).GetOne(`WITH targets(email) AS (VALUES `+values+`)
 SELECT 1 FROM targets t JOIN okwhip_suppressions s
 ON (s.kind='email' AND s.value=t.email) OR (s.kind='domain' AND
   (s.value=split_part(t.email,'@',2) OR right(split_part(t.email,'@',2),length(s.value)+1)='.'||s.value))
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_bulk_campaign_recipients c ON c.email=t.email
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_unsubscribe_tokens u ON u.recipient=t.email
 JOIN okwhip_unsubscribe_audit a ON a.token_id=u.id
 UNION ALL
 SELECT 1 FROM targets t JOIN okwhip_outreach_deliveries d ON d.email=t.email
 JOIN okwhip_mail_feedback f ON f.line='outreach' AND f.reference=d.reference
 WHERE f.kind IN ('complaint','unsubscribe','hard_bounce')
 UNION ALL
 SELECT 1 FROM targets t JOIN recipient_info r ON LOWER(BTRIM(r.recipient,E' \t\n\r\f\013'))=t.email
 JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||r.task_id::text||':'||r.id::text
 JOIN okwhip_mail_feedback f ON f.line='resend' AND f.reference=d.provider_id
 WHERE f.kind IN ('complaint','unsubscribe','hard_bounce')
 LIMIT 1`, args...)
	if err != nil || !row.IsEmpty() {
		return ErrCampaignChanged
	}
	return nil
}
