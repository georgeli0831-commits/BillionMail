package suppression

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// A single lock covers both exact and suffix-domain policy changes. All callers
// take it before BM1 key or queue/contact locks. Mutations take it exclusively.
const advisoryLockID int64 = 0x4f4b5755505531

func AcquireTx(ctx context.Context, tx gdb.TX) error {
	if !Enabled() {
		return nil
	}
	return acquire(ctx, tx, false)
}

func acquire(ctx context.Context, tx gdb.TX, exclusive bool) error {
	if tx == nil {
		return &LookupError{errors.New("missing suppression transaction")}
	}
	if err := ctx.Err(); err != nil {
		return &LookupError{err}
	}
	query := "SELECT pg_advisory_xact_lock_shared(?)"
	if exclusive {
		query = "SELECT pg_advisory_xact_lock(?)"
	}
	if _, err := tx.Ctx(ctx).Exec(query, advisoryLockID); err != nil {
		return &LookupError{err}
	}
	return nil
}

func Check(ctx context.Context, db gdb.DB, recipient string) error {
	if !Enabled() {
		return nil
	}
	if db == nil {
		return &LookupError{errors.New("missing suppression database")}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		return CheckTx(ctx, tx, recipient)
	})
	if err != nil && !IsSuppressed(err) && !IsRecipientError(err) {
		var lookup *LookupError
		if !errors.As(err, &lookup) {
			return &LookupError{err}
		}
	}
	return err
}

func CheckTx(ctx context.Context, tx gdb.TX, recipient string) error {
	blocked, err := GuardTx(ctx, tx, []string{recipient})
	if err != nil {
		return err
	}
	if refusal := blocked[recipient]; refusal != nil {
		return refusal
	}
	return nil
}

func GuardTx(ctx context.Context, tx gdb.TX, recipients []string) (map[string]*ErrSuppressed, error) {
	blocked := map[string]*ErrSuppressed{}
	if !Enabled() {
		return blocked, nil
	}
	if err := AcquireTx(ctx, tx); err != nil {
		return nil, err
	}
	for _, original := range recipients {
		key, err := Normalize("email", original)
		if err != nil {
			return nil, &RecipientError{Recipient: original, Reason: err.Error()}
		}
		domain := key[strings.LastIndexByte(key, '@')+1:]
		row, err := tx.Ctx(ctx).GetOne(`SELECT * FROM okwhip_suppressions
 WHERE (kind='email' AND value=?) OR
 (kind='domain' AND (value=? OR right(?,length(value)+1)='.'||value))
 ORDER BY CASE kind WHEN 'email' THEN 0 ELSE 1 END,id LIMIT 1`, key, domain, domain)
		if err != nil {
			return nil, &LookupError{err}
		}
		if !row.IsEmpty() {
			blocked[original] = &ErrSuppressed{Recipient: original, Entry: entryFromRow(row)}
		}
	}
	return blocked, nil
}
