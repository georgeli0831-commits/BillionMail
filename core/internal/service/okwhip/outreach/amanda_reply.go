package outreach

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

type AmandaReplyInput struct {
	FollowupVersion int64  `json:"followup_version,omitempty"`
	ThreadID        string `json:"thread_id"`
	Body            string `json:"body"`
}
type AmandaReplyConfirm struct {
	FollowupVersion int64  `json:"followup_version,omitempty"`
	ThreadID        string `json:"thread_id"`
	Body            string `json:"body"`
	Fingerprint     string `json:"fingerprint"`
	Confirmed       bool   `json:"confirmed"`
}
type AmandaReplyPreview struct {
	ThreadID    string `json:"thread_id"`
	Recipient   string `json:"recipient"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	Footer      string `json:"footer"`
	Sender      string `json:"sender"`
	Fingerprint string `json:"fingerprint"`
	ExpiresAt   int64  `json:"expires_at"`
}

func PreviewAmandaReply(ctx context.Context, db gdb.DB, actor int64, in AmandaReplyInput) (AmandaReplyPreview, error) {
	p, _, err := liveAmanda().reply(ctx, db, actor, in, "")
	return p, err
}
func DispatchAmandaReply(ctx context.Context, db gdb.DB, actor int64, in AmandaReplyConfirm) (AmandaReceipt, error) {
	if !in.Confirmed || in.Fingerprint == "" || len(in.Fingerprint) > 96 {
		return AmandaReceipt{}, ErrPreview
	}
	_, result, err := liveAmanda().reply(ctx, db, actor, AmandaReplyInput{ThreadID: in.ThreadID, Body: in.Body, FollowupVersion: in.FollowupVersion}, in.Fingerprint)
	return result, err
}

// Never take an address, sender, subject or threading header from the browser.
// Normal replies require an inbound message. Supplements require a separate
// due, versioned owner commitment. Neither path accepts a client-selected address.
func (s amandaService) reply(ctx context.Context, db gdb.DB, actor int64, in AmandaReplyInput, proof string) (AmandaReplyPreview, AmandaReceipt, error) {
	return s.replyDecision(ctx, db, actor, in, proof, nil)
}

// Automatic decisions are created solely by the inbox worker. HTTP callers
// have no way to supply an automatic decision or a destination address.
func (s amandaService) replyDecision(ctx context.Context, db gdb.DB, actor int64, in AmandaReplyInput, proof string, preset *presetReply) (AmandaReplyPreview, AmandaReceipt, error) {
	var p AmandaReplyPreview
	var r Receipt
	var m outreachsmtp.Message
	supplement := in.FollowupVersion != 0
	if supplement && (in.FollowupVersion < 1 || preset != nil) {
		return p, AmandaReceipt{}, errPlan
	}
	if !threadRef.MatchString(in.ThreadID) || preset != nil && (preset.Thread != in.ThreadID || proof != "" || in.Body != "") || preset == nil && (!validText(in.Body, 1, 32000, true) || len(in.Body) > 32000 || strings.TrimSpace(in.Body) != in.Body) {
		return p, AmandaReceipt{}, ErrPreview
	}
	err := s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.Enabled || !a.status.CanSetLimit || a.status.Remaining < 1 {
			return ErrPaused
		}
		var row gdb.Record
		var err error
		if supplement {
			row, err = a.supplementRoot(ctx, tx, in.ThreadID)
			if err != nil {
				return err
			}
			if row["plan_version"].Int64() != in.FollowupVersion || row["plan_status"].String() != "open" || row["due"].Int64() > a.now.Unix() {
				return errPlan
			}
			if _, err = planKey(actor, in.ThreadID, in.FollowupVersion, row["due"].Int64()).open(row["plan_content"].String()); err != nil {
				return errPlan
			}
		} else {
			row, err = tx.Ctx(ctx).GetOne(`SELECT m.*,d.email,COALESCE(d.evidence->>'delivery_address',d.email) AS recipient,
   (SELECT max(id) FROM okwhip_amanda_messages WHERE actor=m.actor AND thread_ref=m.thread_ref) AS version
   FROM okwhip_amanda_messages m JOIN okwhip_outreach_deliveries d ON d.reference=m.thread_ref
   JOIN okwhip_outreach_deliveries e ON e.reference=m.delivery_ref AND e.email=d.email AND e.actor=d.actor AND e.mailbox=d.mailbox
   WHERE m.actor=? AND m.thread_ref=? AND m.direction='in' AND d.actor=m.actor AND d.mailbox=?
   AND d.state='accepted' AND e.state='accepted' ORDER BY m.stamp DESC,m.id DESC LIMIT 1`, actor, in.ThreadID, a.status.Sender)
		}
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrSelection
		}
		email, recipient := row["email"].String(), row["recipient"].String()
		if !outreachsmtp.ValidAmandaRecipient(recipient) || strings.ToLower(recipient) != email {
			return ErrSelection
		}
		if err := bulkmail.CheckAmandaReplyTx(ctx, tx, email); err != nil {
			return ErrSelection
		}
		last, err := readLetter(row)
		if err != nil || (!supplement && !outreachsmtp.ValidAmandaMessageID(last.MessageID)) {
			return ErrUnavailable
		}
		rootID := "<" + in.ThreadID + "@" + outreachsmtp.Domain + ">"
		refs := rootID + " " + last.MessageID
		if supplement {
			last.MessageID = rootID
			refs = rootID
		}
		if preset != nil {
			in.Body, err = a.automaticBody(ctx, db, tx, *preset, row, last)
			if err != nil {
				return err
			}
		}
		expiry := a.now.Add(amandaTTL).Unix()
		if proof != "" {
			expiry, err = checkExpiry(proof, a.now, amandaTTL)
			if err != nil {
				return err
			}
		}
		p = AmandaReplyPreview{ThreadID: in.ThreadID, Recipient: recipient, Subject: replySubject(last.Subject), Body: in.Body,
			Sender: a.status.Sender, Footer: outreachsmtp.AmandaFooter("[个人退订链接，发送时生成]"), ExpiresAt: expiry}
		evidenceForReview := []any{actor, p, row["version"].Int64(), last.MessageID, a.limitVersion, a.status.DailyLimit, a.box.credential}
		if supplement {
			evidenceForReview = append(evidenceForReview, "supplement", in.FollowupVersion, row["plan_content"].String(), row["company_id"].Int64())
		}
		raw, err := json.Marshal(evidenceForReview)
		if err != nil {
			return ErrPreview
		}
		p.Fingerprint = signReview(raw, "amanda-owner-reply", expiry)
		if p.Fingerprint == "" {
			return ErrPreview
		}
		if preset != nil {
			proof = p.Fingerprint
		}
		if proof == "" {
			return nil
		}
		now := s.now().UTC()
		if !hmac.Equal([]byte(proof), []byte(p.Fingerprint)) || now.Unix() >= expiry || now.Add(40*time.Second).Truncate(24*time.Hour) != a.now.Truncate(24*time.Hour) {
			return ErrPreview
		}
		r = Receipt{Reference: amandaReference(proof, 0), Mailbox: p.Sender, Name: a.box.name, Company: a.status.Company, PostalAddress: a.status.PostalAddress}
		decision := map[string]any{"thread_ref": in.ThreadID, "reply_to_event": row["id"].Int64(), "delivery_address": recipient, "confirmed": preset == nil}
		if supplement {
			result, err := tx.Ctx(ctx).GetOne(`UPDATE okwhip_amanda_followups SET status='submitted' WHERE actor=? AND thread_ref=? AND version=? AND status='open' RETURNING version`, actor, in.ThreadID, in.FollowupVersion)
			if err != nil {
				return err
			}
			if result.IsEmpty() {
				return errPlan
			}
			decision["supplement_version"] = in.FollowupVersion
		}
		if preset != nil {
			decision["automatic"] = true
			decision["preset_version"] = preset.Version
		}
		evidence, err := json.Marshal(decision)
		if err != nil {
			return err
		}
		_, domain, _ := strings.Cut(email, "@")
		link, err := reserveAttempt(ctx, db, tx, r, email, domain, actor, now, 0, evidence)
		if err != nil {
			return err
		}
		m = outreachsmtp.Message{Reference: r.Reference, Email: r.Mailbox, Name: r.Name, Credential: a.box.credential, To: recipient,
			Subject: p.Subject, Body: p.Body, Company: r.Company, PostalAddress: r.PostalAddress, UnsubscribeURL: link,
			AutoReply: preset != nil, InReplyTo: last.MessageID, References: refs}
		return recordOutbound(ctx, tx, actor, in.ThreadID, m, now.Unix())
	})
	if err != nil {
		return AmandaReplyPreview{}, AmandaReceipt{}, safe(err)
	}
	if proof == "" {
		return p, AmandaReceipt{}, nil
	}
	done, _ := (service{send: s.send, now: s.now}).deliver(ctx, db, actor, r, m)
	return p, AmandaReceipt{Recipient: m.To, Reference: done.Reference, State: done.State}, nil
}
