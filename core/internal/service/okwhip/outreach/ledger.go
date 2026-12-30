package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	pacingLock     int64 = 0x4f4b574f555431
	experimentLock int64 = 0x4f4b57414231 // bulkmail.lockAB
	outreachGroup        = "OK Whip Workspace opt-outs"
)

// All reservations share a short pacing lock. The U1 policy lock must always
// precede it, so account changes, withdrawals and feedback cannot race admission.
func lockDelivery(ctx context.Context, tx gdb.TX) error {
	if err := suppression.AcquireTx(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock_shared(?)", experimentLock); err != nil {
		return err
	}
	if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", pacingLock); err != nil {
		return err
	}
	return nil
}

func lock(ctx context.Context, tx gdb.TX, domain string) error {
	if err := lockDelivery(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?,hashtext(?))", 0x4f555431, domain); err != nil {
		return err
	}
	row, err := tx.Ctx(ctx).GetOne("SELECT id FROM okwhip_bulk_ab_runs WHERE closed_at=0 LIMIT 1")
	if err != nil {
		return err
	}
	if !row.IsEmpty() {
		return outreachsmtp.ErrDisabled
	}
	return nil
}

func checkHistory(ctx context.Context, tx gdb.TX, state, email, domain string, now time.Time) (int, error) {
	// Check all other addresses, even when the most recent row was for this person.
	other, err := tx.Ctx(ctx).GetOne(`SELECT email,GREATEST(scheduled_at,sent_at) AS contacted
 FROM okwhip_outreach_deliveries WHERE company_domain=? AND email<>? AND state<>'rejected'
 ORDER BY contacted DESC LIMIT 1`, domain, email)
	if err != nil {
		return 0, err
	}
	if !other.IsEmpty() {
		if err = outreachpolicy.CheckDomain(email, other["email"].String(), time.Unix(other["contacted"].Int64(), 0), now); err != nil {
			return 0, err
		}
	}
	row, err := tx.Ctx(ctx).GetOne(`SELECT COUNT(*) FILTER (WHERE d.state='accepted') AS sent,
 MIN(sent_at) FILTER (WHERE d.state='accepted') AS first_at, MAX(sent_at) FILTER (WHERE d.state='accepted') AS last_at,
 BOOL_OR(d.state IN ('sending','unknown') OR EXISTS (
   SELECT 1 FROM okwhip_mail_feedback f WHERE f.line='outreach' AND f.reference=d.reference
   AND f.kind IN ('reply','complaint','hard_bounce','soft_bounce','unsubscribe')
 ) OR EXISTS (
   SELECT 1 FROM okwhip_unsubscribe_audit a JOIN okwhip_unsubscribe_tokens t ON t.id=a.token_id
   WHERE t.provenance='outreach' AND t.task_id=d.id AND t.item_id=d.id AND t.recipient=d.email
 )) AS stopped
 FROM okwhip_outreach_deliveries d WHERE d.email=?`, email)
	if err != nil {
		return 0, err
	}
	if row.IsEmpty() {
		return 0, ErrUnavailable
	}
	sequence := outreachpolicy.Sequence{Sent: row["sent"].Int()}
	if row["stopped"].Bool() || sequence.Sent >= 3 {
		return 0, ErrStopped
	}
	if sequence.Sent > 0 {
		if row["first_at"].Int64() <= 0 {
			return 0, ErrStopped
		}
		sequence.FirstAt = time.Unix(row["first_at"].Int64(), 0)
		sequence.LastAt = time.Unix(row["last_at"].Int64(), 0)
	}
	if !sequence.Due(state, now) {
		return 0, ErrTiming
	}
	return sequence.Sent + 1, nil
}

type mailbox struct {
	email, name, credential string
	limits                  []int
	activated               int64
	limit                   int
}

func selectMailbox(ctx context.Context, tx gdb.TX, now time.Time) (mailbox, error) {
	var none mailbox
	previous, err := tx.Ctx(ctx).GetOne("SELECT mailbox,next_at FROM okwhip_outreach_deliveries ORDER BY id DESC LIMIT 1")
	if err != nil {
		return none, err
	}
	if !previous.IsEmpty() && previous["next_at"].Int64() > now.Unix() {
		return none, ErrTiming
	}
	rows, err := tx.Ctx(ctx).GetAll(`SELECT email,name,credential,limits,activated,active,
 (SELECT COUNT(*) FROM okwhip_outreach_deliveries d WHERE d.mailbox=b.email
  AND ((d.state='accepted' AND d.sent_at>=?) OR (d.state IN ('sending','unknown') AND d.scheduled_at>=?))) AS used,
 EXISTS(SELECT 1 FROM okwhip_outreach_deliveries d WHERE d.mailbox=b.email AND d.state='sending') AS busy
 FROM okwhip_outreach_mailboxes b ORDER BY email FOR UPDATE`, now.Truncate(24*time.Hour).Unix(), now.Truncate(24*time.Hour).Unix())
	if err != nil {
		return none, err
	}
	if len(rows) > 2 {
		return none, ErrQuota
	}
	boxes := make([]mailbox, len(rows))
	available := make([]bool, len(rows))
	last := -1
	reason := ErrQuota
	for i, row := range rows {
		box := mailbox{email: row["email"].String(), name: row["name"].String(), credential: row["credential"].String(), activated: row["activated"].Int64()}
		if previous["mailbox"].String() == box.email {
			last = i
		}
		// AliMail never participates in Workspace rotation.
		if outreachsmtp.ProviderOf(box.credential) == outreachsmtp.ProviderAliyun {
			continue
		}
		if !row["active"].Bool() || row["busy"].Bool() || box.activated <= 0 {
			continue
		}
		if err := json.Unmarshal(row["limits"].Bytes(), &box.limits); err != nil || outreachpolicy.ValidateLimits(box.limits) != nil {
			return none, ErrQuota
		}
		box.limit = outreachpolicy.DailyLimit(time.Unix(box.activated, 0), now, box.limits)
		if row["used"].Int() >= box.limit {
			continue
		}
		if outreachsmtp.ValidateIdentity(box.email, box.name) != nil || outreachsmtp.CheckCredential(box.email, box.credential) != nil {
			reason = outreachsmtp.ErrCredential
			continue
		}
		if err := mailhealth.CheckOutreach(ctx, tx, box.email); err != nil {
			if !errors.Is(err, mailhealth.ErrHeld) {
				return none, err
			}
			reason = ErrPaused
			continue
		}
		boxes[i], available[i] = box, true
	}
	i := outreachpolicy.NextMailbox(last, available)
	if i < 0 {
		return none, reason
	}
	return boxes[i], nil
}

func reserve(ctx context.Context, db gdb.DB, tx gdb.TX, r Receipt, in Input, grant bulkmail.Consent, email, domain string, actor int64, now time.Time) (string, error) {
	interval, err := outreachpolicy.Interval()
	if err != nil {
		return "", err
	}
	evidence, err := json.Marshal(map[string]any{"candidate": in.Candidate, "consent_at": grant.OccurredAt, "step": r.Step})
	if err != nil {
		return "", ErrUnavailable
	}
	return reserveAttempt(ctx, db, tx, r, email, domain, actor, now, interval, evidence)
}

func reserveAttempt(ctx context.Context, db gdb.DB, tx gdb.TX, r Receipt, email, domain string, actor int64, now time.Time, interval time.Duration, evidence []byte) (string, error) {
	if _, err := tx.Ctx(ctx).Exec("INSERT INTO bm_contact_groups(name) VALUES (?) ON CONFLICT(name) DO NOTHING", outreachGroup); err != nil {
		return "", err
	}
	group, err := tx.Ctx(ctx).GetOne("SELECT id FROM bm_contact_groups WHERE name=? FOR SHARE", outreachGroup)
	if err != nil || group["id"].Int64() <= 0 {
		return "", ErrUnavailable
	}
	row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_outreach_deliveries
 (reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES(?,?,?,?,?,?,'sending',?,?) ON CONFLICT(reference) DO NOTHING RETURNING id`,
		r.Reference, email, domain, r.Mailbox, now.Unix(), now.Add(interval).Unix(), string(evidence), actor)
	if err != nil {
		return "", err
	}
	if row.IsEmpty() {
		return "", ErrPreview
	}
	id := row["id"].Int64()
	// GoFrame propagates the transaction in ctx to the U2 store's Exec.
	link, err := unsubscribe.New(db).Issue(ctx, unsubscribe.Reference{
		Recipient: email, TaskID: id, ItemID: id, GroupID: group["id"].Int64(), Provenance: mailhealth.Outreach,
	})
	if err != nil || link.URL == "" {
		return "", ErrUnavailable
	}
	return link.URL, nil
}

// The evidence and API must never include SMTP text, addresses, credentials
// or unsubscribe tokens from the peer's response.
func failureReason(err error) string {
	switch safe(err) {
	case nil:
		return ""
	case outreachsmtp.ErrTransport:
		return "transport"
	case outreachsmtp.ErrAuth:
		return "auth_failed"
	case outreachsmtp.ErrHardBounce:
		return "invalid_address"
	case outreachsmtp.ErrAliFrequency:
		return "ali_frequency"
	case outreachsmtp.ErrAliSpam:
		return "ali_spam"
	case outreachsmtp.ErrRecipientRejected:
		return "recipient_rejected"
	case outreachsmtp.ErrRejected:
		return "rejected"
	case outreachsmtp.ErrDisabled, outreachsmtp.ErrCredential, outreachsmtp.ErrIdentity, outreachsmtp.ErrMessage, errCampaignWindow:
		return "configuration"
	case outreachsmtp.ErrUnknown, ErrUnavailable:
		return "unknown"
	default:
		return "unknown"
	}
}

// Old receipts have no diagnostic. Don't infer one from a previous attempt
// or from feedback that arrived after acceptance.
func storedFailure(state, reason string) string {
	if state == "unknown" && reason == "unknown" {
		return reason
	}
	if state == "rejected" {
		switch reason {
		case "transport", "auth_failed", "invalid_address", "ali_frequency", "ali_spam", "rejected", "recipient_rejected", "configuration":
			return reason
		}
	}
	return ""
}

func finish(db gdb.DB, r Receipt, actor int64, now time.Time, sendErr error) error {
	// A closed tab must not throw away a receipt or re-enable a failed mailbox.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		failure := failureReason(sendErr)
		kind, reason := "", ""
		switch failure {
		case "invalid_address":
			kind, reason = "hard_bounce", failure
		case "ali_frequency", "ali_spam":
			kind, reason = "policy_rejection", failure
		case "auth_failed":
			kind = "auth_failed"
		}
		acquire := suppression.AcquireTx
		if kind != "" {
			acquire = suppression.AcquirePublicOptOutTx
		}
		if err := acquire(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", pacingLock); err != nil {
			return err
		}
		if kind == "auth_failed" {
			if _, err := tx.Ctx(ctx).Exec("UPDATE okwhip_outreach_mailboxes SET active=false,updated_by=? WHERE email=?", actor, r.Mailbox); err != nil {
				return err
			}
		}
		var sentAt int64
		if r.State == "accepted" {
			sentAt = now.Unix()
		}
		row, err := tx.Ctx(ctx).GetOne(`UPDATE okwhip_outreach_deliveries
 SET state=?,sent_at=?,next_at=next_at+GREATEST(0,(CASE WHEN evidence->>'amanda_review_id' IS NOT NULL THEN ?::BIGINT ELSE ?::BIGINT END)-scheduled_at),
 evidence=CASE WHEN ?::text<>'' AND evidence->>'amanda_review_id' IS NOT NULL
 THEN jsonb_set(evidence,'{failure_reason}',to_jsonb(?::text)) ELSE evidence END
 WHERE reference=? AND state='sending' AND mailbox=? AND actor=? RETURNING email`, r.State, sentAt, ceilSecond(now), now.Unix(), failure, failure, r.Reference, r.Mailbox, actor)
		if err != nil || row.IsEmpty() {
			return ErrUnavailable
		}
		if kind == "hard_bounce" {
			if _, _, err := suppression.ApplyPublicOptOutTx(ctx, tx, row["email"].String(), "mail_hard_bounce", "system"); err != nil {
				return err
			}
		}
		if kind != "" {
			_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor,reason)
 VALUES('outreach',?,?,?,?,0,?) ON CONFLICT DO NOTHING`, r.Reference, kind, r.Mailbox, now.Unix(), reason)
			return err
		}
		return nil
	})
}
