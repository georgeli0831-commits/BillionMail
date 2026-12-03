package unsubscribe

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func safeError(err error) error {
	if err == nil || errors.Is(err, ErrUnknownToken) || errors.Is(err, ErrExpiredToken) {
		return err
	}
	var invalid *ValidationError
	var limited *RateLimitError
	if errors.As(err, &invalid) || errors.As(err, &limited) || IsUnavailable(err) {
		return err
	}
	return &UnavailableError{err}
}

func (s *Store) transaction(ctx context.Context, run func(context.Context, gdb.TX) (Result, error)) (Result, error) {
	if s == nil || s.DB == nil {
		return Result{}, &UnavailableError{errors.New("missing unsubscribe database")}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result Result
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) (err error) {
		result, err = run(ctx, tx.Ctx(ctx))
		return err
	})
	if err != nil {
		return Result{}, safeError(err)
	}
	return result, nil
}

func applyTx(ctx context.Context, tx gdb.TX, ref Reference, source string, tokenID int64, mutation Mutation) (Result, error) {
	if err := validateReference(ref, false); err != nil {
		return Result{}, err
	}
	entry, existing, err := suppression.ApplyPublicOptOutTx(ctx, tx, ref.Recipient, source, "public")
	if err != nil {
		return Result{}, err
	}
	// The unique suppression entry ID is the active generation. Deletion and a
	// later explicit opt-out create a new ID; a token is never forever consumed.
	now := time.Now().Unix()
	_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_unsubscribe_audit
 (suppression_id,actor,source,token_id,group_id,api_template_id,task_id,log_id,item_id,created_at,updated_at)
 VALUES (?,'public',?,?,?,?,?,?,?,?,?) ON CONFLICT(suppression_id) DO NOTHING`,
		entry.ID, source, tokenID, ref.GroupID, ref.APITemplateID, ref.TaskID, ref.LogID, ref.ItemID, now, now)
	if err != nil {
		return Result{}, err
	}
	if mutation != nil {
		if err = mutation(ctx, tx.Ctx(ctx), ref); err != nil {
			return Result{}, err
		}
	}
	return Result{Entry: entry, Existing: existing}, nil
}

func (s *Store) Consume(ctx context.Context, token string, mutation Mutation) (Result, error) {
	key, err := tokenHash(token)
	if err != nil {
		return Result{}, err
	}
	return s.transaction(ctx, func(ctx context.Context, tx gdb.TX) (Result, error) {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return Result{}, err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_unsubscribe_tokens WHERE token_hash=? AND purpose='unsubscribe'`, key)
		if err != nil {
			return Result{}, err
		}
		if row.IsEmpty() {
			return Result{}, ErrUnknownToken
		}
		if row["expires_at"].Int64() <= s.currentTime().Unix() {
			return Result{}, ErrExpiredToken
		}
		return applyTx(ctx, tx, referenceFromRow(row), "u2_token", row["id"].Int64(), mutation)
	})
}

func (s *Store) Manual(ctx context.Context, email, remoteAddr string, mutation Mutation) (Result, error) {
	if !AllowManualAcceptance() {
		return Result{}, ErrRecipientProofRequired
	}
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return Result{}, &ValidationError{"enter an exact email address"}
	}
	ip, err := remoteIP(remoteAddr)
	if err != nil {
		return Result{}, err
	}
	ref := Reference{Recipient: email, Provenance: "manual"}
	return s.transaction(ctx, func(ctx context.Context, tx gdb.TX) (Result, error) {
		result, err := applyTx(ctx, tx, ref, "u2_manual", 0, nil)
		if err != nil {
			return Result{}, err
		}
		if !result.Existing {
			if err = manualLimitsTx(ctx, tx, ip, key, s.currentTime()); err != nil {
				return Result{}, err
			}
		}
		if mutation != nil {
			if err = mutation(ctx, tx, ref); err != nil {
				return Result{}, err
			}
		}
		return result, nil
	})
}

// ApplyLegacyTx is called only after the caller verifies the legacy signature
// and original group identity. It never bypasses that verification or opens a
// nested transaction; suppression/audit/group mutation share the caller's TX.
func ApplyLegacyTx(ctx context.Context, tx gdb.TX, ref Reference, mutation Mutation) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := applyTx(ctx, tx, ref, "u2_legacy", 0, mutation)
	return result, safeError(err)
}

func (s *Store) ApplyLegacyTx(ctx context.Context, tx gdb.TX, ref Reference, mutation Mutation) (Result, error) {
	return ApplyLegacyTx(ctx, tx, ref, mutation)
}
