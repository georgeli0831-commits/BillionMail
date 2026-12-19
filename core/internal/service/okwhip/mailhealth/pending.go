package mailhealth

import (
	"context"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

// A receipt can arrive before the corresponding HTTPS response has been
// persisted. Check under the same exclusive gate as the incoming webhook.
// A storage failure leaves the original event available for admin review.
func MatchPending(ctx context.Context, db gdb.DB, reference string) error {
	if db == nil || reference == "" {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		list, err := tx.Ctx(ctx).GetAll(`SELECT kind FROM okwhip_unmatched_resend_events
 WHERE reference=? AND NOT matched`, reference)
		if err != nil {
			return err
		}
		for _, row := range list {
			e := Event{Line: Resend, Reference: reference, Kind: row["kind"].String()}
			if err = recordLocked(ctx, tx, 0, e, []string{e.Kind}, false); err != nil {
				return err
			}
		}
		return nil
	})
}

const lateReceipt = `EXISTS(SELECT 1 FROM sent s WHERE s.line='resend' AND s.reference=p.reference)`

// If an acknowledgement committed but matching failed, defer new admissions
// on both lines until the verified event has been applied. Transactional IDs
// with no corresponding managed dispatch must not pause unrelated campaigns.
func checkPending(ctx context.Context, tx gdb.TX) error {
	row, err := tx.Ctx(ctx).GetOne(receipts + `SELECT 1 FROM okwhip_unmatched_resend_events p
 WHERE NOT p.matched AND ` + lateReceipt + ` LIMIT 1`)
	if err != nil {
		return err
	}
	if !row.IsEmpty() {
		return ErrHeld
	}
	return nil
}

func pendingReviews(ctx context.Context, tx gdb.TX, now time.Time) ([]Receipt, error) {
	// Keep separate bounds so an influx on one line cannot hide the other.
	list, err := tx.Ctx(ctx).GetAll(receipts+`(SELECT 'outreach' AS line,reference,mailbox,email,state,scheduled_at AS stamp
 FROM okwhip_outreach_deliveries WHERE state IN ('sending','unknown') AND scheduled_at<=?
 ORDER BY scheduled_at,id LIMIT 20)
 UNION ALL
 (SELECT 'resend',p.reference,'','',p.kind,p.received_at FROM okwhip_unmatched_resend_events p
 WHERE NOT p.matched AND (p.reviewed_at=0 OR `+lateReceipt+`)
 ORDER BY p.received_at,p.reference,p.kind LIMIT 20)`, now.Add(-10*time.Minute).Unix())
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(list))
	for _, r := range list {
		out = append(out, Receipt{0, r["line"].String(), r["reference"].String(), r["mailbox"].String(), r["email"].String(), r["state"].String(), r["stamp"].Int64()})
	}
	return out, nil
}
