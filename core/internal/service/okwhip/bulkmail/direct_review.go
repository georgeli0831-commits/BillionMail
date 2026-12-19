package bulkmail

import (
	"context"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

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

// A signed selection may be a subset, in the user's chosen order. Only the
// unsubmitted suffix is checked for send history; already accepted items
// must be verified against the exact preview sequence by the caller.
func CheckDirectRecipientsTx(ctx context.Context, tx gdb.TX, r Review, addresses []string, start int) ([]string, error) {
	if len(addresses) > maxManualRecipients || start < 0 || start >= len(addresses) {
		return nil, ErrCampaignChanged
	}
	allowed := make(map[string]string)
	for _, row := range r.Snapshot.Rows {
		if row.Status == StatusEligible {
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
	if err := verifyManualSources(ctx, tx, emails[start:]); err != nil {
		return nil, err
	}
	if err := verifyCampaignRecipients(ctx, tx, emails[start:]); err != nil {
		return nil, err
	}
	return emails, nil
}
