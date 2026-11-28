package suppression

import (
	"context"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// The registry preserves the terminal policy decision even after its originating
// suppression entry is removed. Upstream status columns retain their own meaning.
func DispatchSchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_suppressed_dispatch (
 kind TEXT NOT NULL CHECK(kind IN ('api','campaign')), item_id BIGINT NOT NULL,
 recipient TEXT NOT NULL, suppression_key TEXT NOT NULL, created_at BIGINT NOT NULL,
 PRIMARY KEY(kind,item_id))`}
}

func MarkSuppressedTx(ctx context.Context, tx gdb.TX, kind string, id int64, recipient string, refusal *ErrSuppressed) error {
	if !Enabled() {
		return nil
	}
	if err := AcquireTx(ctx, tx); err != nil {
		return err
	}
	if refusal == nil || id <= 0 || (kind != "api" && kind != "campaign") {
		return &LookupError{errors.New("invalid suppression dispatch decision")}
	}
	_, err := tx.Exec(`INSERT INTO okwhip_suppressed_dispatch
 (kind,item_id,recipient,suppression_key,created_at) VALUES(?,?,?,?,?)
 ON CONFLICT(kind,item_id) DO NOTHING`, kind, id, recipient, refusal.Entry.Kind+":"+refusal.Entry.Value, time.Now().Unix())
	if err != nil {
		return &LookupError{err}
	}
	return nil
}

func CheckDispatch(ctx context.Context, db gdb.DB, kind string, id int64, recipient string) error {
	if !Enabled() {
		return nil
	}
	if db == nil {
		return &LookupError{errors.New("missing suppression database")}
	}
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := AcquireTx(ctx, tx); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT recipient,suppression_key FROM okwhip_suppressed_dispatch WHERE kind=? AND item_id=?`, kind, id)
		if err != nil {
			return &LookupError{err}
		}
		if !row.IsEmpty() {
			return &ErrSuppressed{Recipient: recipient, Entry: Entry{Kind: "terminal", Value: row["suppression_key"].String()}}
		}
		return CheckTx(ctx, tx, recipient)
	})
	if err != nil && !IsSuppressed(err) && !IsRecipientError(err) {
		var lookup *LookupError
		if !errors.As(err, &lookup) {
			return &LookupError{Err: err}
		}
	}
	return err
}
