package outreach

import (
	"context"
	"strings"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

func readAliHistory(ctx context.Context, credential string, c outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
	return outreachsmtp.ReadAmandaReports(ctx, brokerhttp.DialMailbox, credential, c, lookup)
}

// Revisit previously unrecognized AliMail reports once, in bounded pages.
// A separate cursor avoids replaying customer replies or queuing presets.
// No network I/O is performed while holding an outbound or suppression lock.
func (s amandaService) backfillReports(ctx context.Context, db gdb.DB, actor int64, read inboxRead) error {
	row, err := db.GetOne(ctx, `SELECT uid_validity,last_uid,ali_history_uid FROM okwhip_amanda_inbox
 WHERE actor=? AND NOT ali_history_done AND uid_validity>0 AND last_uid>0 AND NOT backlog AND NOT sync_error`, actor)
	if err != nil || row.IsEmpty() {
		return err
	}
	before := outreachsmtp.AmandaCursor{UIDValidity: row["uid_validity"].Uint32(), LastUID: row["ali_history_uid"].Uint32()}
	end := row["last_uid"].Uint32()
	var credential string
	err = s.transaction(ctx, db, actor, AmandaLookup{}, func(_ context.Context, _ gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit || read == nil {
			return ErrPaused
		}
		credential = a.box.credential
		return nil
	})
	if err != nil {
		return safe(err)
	}
	lookup := func(ref string) (string, error) {
		if !threadRef.MatchString(ref) {
			return "", nil
		}
		r, e := db.GetOne(ctx, `SELECT email FROM okwhip_outreach_deliveries WHERE actor=? AND mailbox=? AND reference=? AND state='accepted'
        AND coalesce(evidence->>'channel','amanda')<>'directmail'`, actor, outreachsmtp.AmandaEmail, ref)
		if e != nil || r.IsEmpty() {
			return "", e
		}
		return r["email"].String(), nil
	}
	scan, err := read(ctx, credential, before, lookup)
	if err != nil || len(scan.Replies) > 0 || scan.Cursor.UIDValidity != before.UIDValidity || scan.Cursor.LastUID < before.LastUID ||
		scan.Scanned < 0 || scan.Scanned > outreachsmtp.MaxAmandaScan || scan.Unmatched < 0 || scan.Unmatched+len(scan.Reports) != scan.Scanned ||
		(scan.More && scan.Cursor.LastUID == before.LastUID) {
		return ErrUnavailable
	}
	done := !scan.More || scan.Cursor.LastUID >= end
	err = s.withPolicy(ctx, db, actor, AmandaLookup{}, len(scan.Reports) > 0, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit || a.box.credential != credential {
			return ErrPaused
		}
		locked, e := tx.Ctx(ctx).GetOne(`SELECT actor FROM okwhip_amanda_inbox WHERE actor=? AND uid_validity=? AND last_uid>=?
          AND NOT ali_history_done AND ali_history_uid=? FOR UPDATE`, actor, before.UIDValidity, end, before.LastUID)
		if e != nil || locked.IsEmpty() {
			return e
		}
		matched := 0
		for _, v := range scan.Reports {
			if v.UID > end {
				continue
			}
			if v.UID <= before.LastUID || v.UID > scan.Cursor.LastUID || !v.ValidClassification() || v.Reason == "" {
				return ErrUnavailable
			}
			// A newly matched notification was previously included in unmatched_count.
			// Do not decrement the counter if the observation already exists.
			check, e := tx.Ctx(ctx).GetOne(`SELECT EXISTS(SELECT 1 FROM okwhip_mail_feedback f
               WHERE f.line='outreach' AND f.reference=d.reference AND f.kind=?) AS seen
               FROM okwhip_outreach_deliveries d WHERE d.actor=? AND d.mailbox=? AND d.reference=? AND d.email=? AND d.state='accepted'
               AND coalesce(d.evidence->>'channel','amanda')<>'directmail'`, v.Kind, actor, a.status.Sender, v.Reference, strings.ToLower(v.Recipient))
			if e != nil {
				return e
			}
			if check.IsEmpty() || check["seen"].Bool() {
				continue
			}
			if e = a.storeInboxFeedback(ctx, tx, v); e != nil {
				return e
			}
			matched++
		}
		_, e = tx.Ctx(ctx).Exec(`UPDATE okwhip_amanda_inbox SET ali_history_done=?,ali_history_uid=?,
          unmatched_count=greatest(0,unmatched_count-?) WHERE actor=?`, done, min(end, scan.Cursor.LastUID), matched, actor)
		return e
	})
	return safe(err)
}
