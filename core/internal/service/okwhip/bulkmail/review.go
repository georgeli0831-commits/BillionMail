package bulkmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"billionmail-core/internal/service/okwhip/customerbatch"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/google/uuid"
)

var (
	ErrReviewConflict = errors.New("review request key was reused with another selection")
	ErrReviewNotFound = errors.New("review does not exist")
)

type ReviewInput struct {
	BatchID        int64   `json:"batch_id"`
	CompanyIDs     []int64 `json:"company_ids"`
	IdempotencyKey string  `json:"idempotency_key"`
}

type ReviewSummary struct {
	ID             int64  `json:"id"`
	BatchID        int64  `json:"batch_id"`
	CreatedAt      int64  `json:"created_at"`
	CreatedBy      int64  `json:"created_by"`
	Status         string `json:"status"`
	RecipientCount int    `json:"recipient_count"`
}

type Review struct {
	ReviewSummary
	Snapshot PreviewResult   `json:"snapshot"`
	Campaign *CampaignResult `json:"campaign,omitempty"`
}

type ReviewPage struct {
	List []ReviewSummary `json:"list"`
}

const reviewSummaryColumns = "id,batch_id,created_at,created_by,status,recipient_count"
const reviewColumns = reviewSummaryColumns + ",snapshot,input_hash"

// SubmitReview stores a server-produced snapshot for staff to inspect. It
// neither grants consent nor creates a campaign or email queue entry.
func SubmitReview(ctx context.Context, db gdb.DB, actorID int64, in ReviewInput) (Review, error) {
	empty := Review{}
	if in.BatchID <= 0 || len(in.CompanyIDs) == 0 || len(in.CompanyIDs) > 50 {
		return empty, customerbatch.ErrInvalid
	}
	companyIDs := slices.Clone(in.CompanyIDs)
	slices.Sort(companyIDs)
	for i, id := range companyIDs {
		if id <= 0 || (i > 0 && id == companyIDs[i-1]) {
			return empty, customerbatch.ErrInvalid
		}
	}
	selection := PreviewInput{BatchID: in.BatchID, CompanyIDs: companyIDs}
	return submitReview(ctx, db, actorID, in.BatchID, in.IdempotencyKey, selection, func(ctx context.Context) (PreviewResult, error) {
		return Preview(ctx, db, selection)
	})
}

func submitReview(ctx context.Context, db gdb.DB, actorID, batchID int64, idempotencyKey string, selection any,
	preview func(context.Context) (PreviewResult, error),
) (Review, error) {
	empty := Review{}
	key, err := uuid.Parse(idempotencyKey)
	if db == nil || actorID <= 0 || err != nil || key == uuid.Nil || key.String() != idempotencyKey {
		return empty, customerbatch.ErrInvalid
	}
	encoded, err := json.Marshal(selection)
	if err != nil {
		return empty, err
	}
	digest := sha256.Sum256(encoded)
	fingerprint := hex.EncodeToString(digest[:])
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	replayQuery := "SELECT " + reviewColumns + " FROM okwhip_bulk_mail_reviews WHERE created_by=? AND idempotency_key=?"
	previous, err := db.GetOne(ctx, replayQuery, actorID, idempotencyKey)
	if err != nil {
		return empty, err
	}
	if !previous.IsEmpty() {
		return replayReview(previous, fingerprint)
	}
	snapshot, err := preview(ctx)
	if err != nil {
		return empty, err
	}
	encoded, err = json.Marshal(snapshot)
	if err != nil {
		return empty, err
	}
	var result Review
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_bulk_mail_reviews
 (batch_id,created_at,created_by,recipient_count,idempotency_key,input_hash,snapshot)
 VALUES (NULLIF(CAST(? AS BIGINT),0),?,?,?,?,?,?::jsonb) ON CONFLICT (created_by,idempotency_key) DO NOTHING RETURNING `+
			reviewColumns, batchID, time.Now().Unix(), actorID, len(snapshot.Rows), idempotencyKey, fingerprint, string(encoded))
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			row, err = tx.Ctx(ctx).GetOne(replayQuery, actorID, idempotencyKey)
			if err != nil {
				return err
			}
		}
		result, err = replayReview(row, fingerprint)
		return err
	})
	return result, err
}

func ListReviews(ctx context.Context, db gdb.DB, batchID int64) (ReviewPage, error) {
	page := ReviewPage{List: []ReviewSummary{}}
	if db == nil || batchID <= 0 {
		return page, customerbatch.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	rows, err := db.GetAll(ctx, "SELECT "+reviewSummaryColumns+
		" FROM okwhip_bulk_mail_reviews WHERE batch_id=? ORDER BY id DESC LIMIT 30", batchID)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, reviewSummary(row))
	}
	return page, nil
}

// ListDirectReviews exposes only the caller's table and hand-entered reviews.
// Customer batches retain their separate membership and listing rules.
func ListDirectReviews(ctx context.Context, db gdb.DB, actorID int64) (ReviewPage, error) {
	page := ReviewPage{List: []ReviewSummary{}}
	if db == nil || actorID <= 0 {
		return page, customerbatch.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	rows, err := db.GetAll(ctx, "SELECT "+reviewSummaryColumns+
		" FROM okwhip_bulk_mail_reviews WHERE batch_id IS NULL AND created_by=? ORDER BY id DESC LIMIT 30", actorID)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, reviewSummary(row))
	}
	return page, nil
}

// Batch reviews are shared with staff who have the relevant batch permission.
// A sheet or hand-entered review has no batch and belongs only to its author.
// Use this predicate before reading either its snapshot or a queued receipt.
const visibleReviewByID = " WHERE r.id=? AND (r.batch_id IS NOT NULL OR r.created_by=?)"
const visibleReviewQuery = "SELECT " + reviewColumns + " FROM okwhip_bulk_mail_reviews r" + visibleReviewByID

func GetReview(ctx context.Context, db gdb.DB, actorID, id int64) (Review, error) {
	if db == nil || actorID <= 0 || id <= 0 {
		return Review{}, customerbatch.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	row, err := db.GetOne(ctx, visibleReviewQuery, id, actorID)
	if err != nil {
		return Review{}, err
	}
	review, err := reviewFromRow(row)
	if err != nil {
		return Review{}, err
	}
	queued, err := db.GetOne(ctx, "SELECT task_id,recipient_count FROM okwhip_bulk_campaigns WHERE review_id=?", id)
	if err != nil {
		return Review{}, err
	}
	if !queued.IsEmpty() {
		review.Campaign = &CampaignResult{TaskID: queued["task_id"].Int64(), RecipientCount: queued["recipient_count"].Int()}
	}
	return review, nil
}

func replayReview(row gdb.Record, fingerprint string) (Review, error) {
	if !row.IsEmpty() && row["input_hash"].String() != fingerprint {
		return Review{}, ErrReviewConflict
	}
	return reviewFromRow(row)
}

func reviewFromRow(row gdb.Record) (Review, error) {
	if row.IsEmpty() {
		return Review{}, ErrReviewNotFound
	}
	out := Review{ReviewSummary: reviewSummary(row)}
	err := json.Unmarshal(row["snapshot"].Bytes(), &out.Snapshot)
	return out, err
}

func reviewSummary(row gdb.Record) ReviewSummary {
	return ReviewSummary{
		ID: row["id"].Int64(), BatchID: row["batch_id"].Int64(), CreatedAt: row["created_at"].Int64(),
		CreatedBy: row["created_by"].Int64(), Status: row["status"].String(), RecipientCount: row["recipient_count"].Int(),
	}
}
