package outreach

import (
	"billionmail-core/internal/service/okwhip/bulkmail"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"strconv"
	"strings"
)

func (d AmandaDraft) lookup() AmandaLookup {
	return AmandaLookup{ReviewID: d.ReviewID, ReviewIDs: d.ReviewIDs}
}

func (in AmandaLookup) valid() bool {
	if in.ReviewIDs == nil {
		return in.ReviewID >= 0
	}
	if len(in.ReviewIDs) < 1 || len(in.ReviewIDs) > 20 || in.ReviewIDs[0] != in.ReviewID {
		return false
	}
	seen := make(map[int64]bool, len(in.ReviewIDs))
	for _, id := range in.ReviewIDs {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// A sheet is stored as existing immutable, owner-scoped snapshots. Combine
// only for this request. Each receipt remains attached to its actual source,
// so reopening any of the individual lists still shows its own history.
func (a *amandaSnapshot) loadSelections(ctx context.Context, tx gdb.TX, in AmandaLookup) error {
	ids := in.ReviewIDs
	if ids == nil {
		ids = []int64{in.ReviewID}
	}
	a.sources = make(map[string]int64)
	args := []any{a.status.Sender, a.actor}
	for i, id := range ids {
		r, err := bulkmail.DirectReviewTx(ctx, tx, a.actor, id)
		if err != nil || r.Campaign != nil || r.BatchID != 0 || r.Snapshot.BatchID != 0 || len(r.Snapshot.Rows) == 0 || len(r.Snapshot.Rows) > 50 {
			return ErrSelection
		}
		for _, row := range r.Snapshot.Rows {
			if a.sources[row.Email] != 0 {
				return ErrSelection
			}
			a.sources[row.Email] = id
		}
		if i == 0 {
			a.review = r
		} else {
			a.review.Snapshot.Rows = append(a.review.Snapshot.Rows, r.Snapshot.Rows...)
			a.review.RecipientCount += r.RecipientCount
		}
		args = append(args, strconv.FormatInt(id, 10))
	}
	marks := strings.Repeat("?,", len(ids)-1) + "?"
	rows, err := tx.Ctx(ctx).GetAll(`SELECT root.reference,root.state,root.sent_at,root.evidence->>'delivery_address' AS recipient,
 delivery.reason, delivery.bounced_at, response.replied_at
 FROM okwhip_outreach_deliveries root `+deliveryJoins+`
 WHERE root.mailbox=? AND root.actor=? AND root.evidence->>'amanda_review_id' IN (`+marks+`) ORDER BY root.id`, args...)
	if err != nil {
		return err
	}
	for _, r := range rows {
		a.status.Receipts = append(a.status.Receipts, AmandaReceipt{DeliverySignals: readSignals(r), SentAt: r["sent_at"].Int64(), Recipient: r["recipient"].String(), State: r["state"].String(), Reference: r["reference"].String()})
	}
	return nil
}

// Bind the latest events to the preview even for the acknowledged prefix.
// A missing event is not a grant. A change or a withdrawal invalidates a batch.
func amandaConsentSnapshot(ctx context.Context, tx gdb.TX, emails []string) (map[string]bulkmail.Consent, error) {
	out := make(map[string]bulkmail.Consent)
	for i := 0; i < len(emails); i += 50 {
		part, err := bulkmail.LookupConsentTx(ctx, tx, emails[i:min(i+50, len(emails))])
		if err != nil {
			return nil, err
		}
		for email, c := range part {
			out[email] = c
		}
	}
	return out, nil
}
