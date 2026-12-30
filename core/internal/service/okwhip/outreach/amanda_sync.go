package outreach

import (
	"context"
	"strings"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

type inboxRead func(context.Context, string, outreachsmtp.AmandaCursor, outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error)

func readAmandaMailbox(ctx context.Context, credential string, cursor outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
	return outreachsmtp.ReadAmandaReplies(ctx, brokerhttp.DialMailbox, credential, cursor, lookup)
}

func (s amandaService) syncInbox(ctx context.Context, db gdb.DB, actor int64, read inboxRead) (AmandaThreads, error) {
	var out AmandaThreads
	var credential string
	var backlog bool
	reviewHistory := true
	var cursor outreachsmtp.AmandaCursor
	err := s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit || read == nil {
			return ErrPaused
		}
		credential = a.box.credential
		row, err := tx.Ctx(ctx).GetOne("SELECT uid_validity,last_uid,backlog,optout_before FROM okwhip_amanda_inbox WHERE actor=?", actor)
		if err == nil && !row.IsEmpty() {
			backlog = row["backlog"].Bool()
			reviewHistory = row["optout_before"].Int64() > 0
			cursor = outreachsmtp.AmandaCursor{UIDValidity: row["uid_validity"].Uint32(), LastUID: row["last_uid"].Uint32()}
		}
		return err
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}

	// Never hold the sending or opt-out locks during IMAP or expose text to
	// SQL. The reference is our own high-entropy ID, not an inbound subject.
	lookup := func(ref string) (string, error) {
		if !threadRef.MatchString(ref) {
			return "", nil
		}
		r, err := db.GetOne(ctx, "SELECT email FROM okwhip_outreach_deliveries WHERE actor=? AND mailbox=? AND reference=? AND state='accepted'", actor, outreachsmtp.AmandaEmail, ref)
		if err != nil || r.IsEmpty() {
			return "", err
		}
		return r["email"].String(), nil
	}
	scan, readErr := read(ctx, credential, cursor, lookup)
	failed := readErr != nil || scan.Scanned < 0 || scan.Scanned > outreachsmtp.MaxAmandaScan || scan.Unmatched < 0 ||
		len(scan.Replies)+len(scan.Reports)+scan.Unmatched != scan.Scanned || scan.Cursor.UIDValidity == 0 ||
		(cursor.UIDValidity == scan.Cursor.UIDValidity && scan.Cursor.LastUID < cursor.LastUID)
	writePolicy := reviewHistory || !failed && (len(scan.Replies) > 0 || len(scan.Reports) > 0)
	err = s.withPolicy(ctx, db, actor, AmandaLookup{}, writePolicy, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit || credential != a.box.credential {
			return ErrPaused
		}
		if failed {
			// Do not overwrite a more recent concurrent successful scan.
			r, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_inbox(actor,sync_error) VALUES(?,true)
 ON CONFLICT(actor) DO UPDATE SET sync_error=true WHERE okwhip_amanda_inbox.uid_validity=? AND okwhip_amanda_inbox.last_uid=? RETURNING optout_before`, actor, cursor.UIDValidity, cursor.LastUID)
			if err == nil && reviewHistory && !r.IsEmpty() {
				return a.reviewArchivedInbox(ctx, tx, r["optout_before"].Int64())
			}
			return err
		}
		// Compare-and-swap, including UIDVALIDITY, keeps simultaneous manual
		// and scheduled polls from regressing a cursor or double-counting.
		// A failed insert or suppression check rolls back this update too.
		r, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_inbox(actor,last_sync,uid_validity,last_uid,unmatched_count,backlog)
 VALUES(?,?,?,?,?,?) ON CONFLICT(actor) DO UPDATE SET
 last_sync=greatest(okwhip_amanda_inbox.last_sync,excluded.last_sync),sync_error=false,
 uid_validity=excluded.uid_validity,last_uid=excluded.last_uid,backlog=excluded.backlog,
 unmatched_count=excluded.unmatched_count + CASE WHEN okwhip_amanda_inbox.uid_validity=excluded.uid_validity
 THEN okwhip_amanda_inbox.unmatched_count ELSE 0 END
 WHERE okwhip_amanda_inbox.uid_validity=? AND okwhip_amanda_inbox.last_uid=? RETURNING optout_before`,
			actor, a.now.Unix(), scan.Cursor.UIDValidity, scan.Cursor.LastUID, scan.Unmatched, scan.More, cursor.UIDValidity, cursor.LastUID)
		if err != nil || r.IsEmpty() {
			return err
		}
		if reviewHistory {
			if err := a.reviewArchivedInbox(ctx, tx, r["optout_before"].Int64()); err != nil {
				return err
			}
		}
		for _, v := range scan.Reports {
			if !v.ValidClassification() {
				return ErrUnavailable
			}
			if err := a.storeInboxFeedback(ctx, tx, v); err != nil {
				return err
			}
		}
		// Never auto-reply to a bootstrap, UID reset or backlog. Check both
		// boundaries: the final batch has More=false even during catch-up.
		allowPreset := !reviewHistory && !backlog && !scan.More && cursor.UIDValidity == scan.Cursor.UIDValidity
		for _, v := range scan.Replies {
			linked, err := a.linkReply(ctx, tx, v, allowPreset)
			if err != nil {
				return err
			}
			if linked {
				out.Synced++
			}
		}
		out.Scanned = scan.Scanned
		return nil
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}
	if failed {
		return AmandaThreads{}, ErrUnavailable
	}
	return out, nil
}

// Revalidate the exact owner, mailbox, accepted reference and recipient after
// the IMAP session. Never change acceptance history or store a DSN's contents.
func (a amandaSnapshot) inboxFeedback(ctx context.Context, tx gdb.TX, ref, email, kind string) error {
	return a.storeInboxFeedback(ctx, tx, outreachsmtp.AmandaDeliveryReport{Reference: ref, Recipient: email, Kind: kind})
}

func (a amandaSnapshot) storeInboxFeedback(ctx context.Context, tx gdb.TX, v outreachsmtp.AmandaDeliveryReport) error {
	ref, email, kind := v.Reference, v.Recipient, v.Kind
	if !threadRef.MatchString(ref) || !outreachsmtp.ValidAmandaRecipient(email) {
		return ErrUnavailable
	}
	email = strings.ToLower(email)
	// Only AliMail's own notices carry a UID here. Their original wire From
	// must never be used to attribute a failure to a DirectMail delivery.
	// An unclassified DSN can arrive before Ali's specific policy report.
	// Give that upgrade a fresh event id above any prior acknowledgement.
	// Replays or less specific reports must not advance the pause version.
	r, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor,reason)
 SELECT 'outreach',reference,?,mailbox,?,actor,? FROM okwhip_outreach_deliveries
 WHERE actor=? AND mailbox=? AND reference=? AND email=? AND state='accepted'
 AND (? OR coalesce(evidence->>'channel','amanda')<>'directmail')
 ON CONFLICT(line,reference,kind) DO UPDATE SET
 id=EXCLUDED.id, stamp=EXCLUDED.stamp, reason=EXCLUDED.reason
 WHERE EXCLUDED.kind='policy_rejection' AND EXCLUDED.reason IN ('ali_frequency','ali_spam')
 AND okwhip_mail_feedback.reason='' AND okwhip_mail_feedback.mailbox=EXCLUDED.mailbox
 AND okwhip_mail_feedback.actor=EXCLUDED.actor RETURNING id`, kind, a.now.Unix(), v.Reason, a.actor, a.status.Sender, ref, email, v.UID == 0)
	if err != nil || r.IsEmpty() || (kind != "hard_bounce" && kind != "unsubscribe") {
		return err
	}
	if _, _, err = suppression.ApplyPublicOptOutTx(ctx, tx, email, "mail_"+kind, "system"); err != nil {
		return err
	}
	// Verify the same suppression path used by other sending channels.
	blocked, err := suppression.GuardTx(ctx, tx, []string{email})
	if err != nil || blocked[email] == nil {
		return ErrUnavailable
	}
	_, err = tx.Ctx(ctx).Exec(`DELETE FROM okwhip_amanda_preset_queue q USING okwhip_amanda_messages m,okwhip_outreach_deliveries d
 WHERE q.actor=? AND m.actor=q.actor AND m.id=q.message_id AND d.reference=m.delivery_ref AND d.actor=q.actor AND d.email=?`, a.actor, email)
	return err
}
