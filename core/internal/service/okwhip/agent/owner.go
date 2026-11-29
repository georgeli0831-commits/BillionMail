package agent

import (
	"context"
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/database/gdb"
)

func safeStorage(err error) error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	return ErrUnavailable
}
func ownerReplay(tx gdb.TX, actorID int64, key, hash string) (bool, int64, error) {
	row, err := tx.GetOne(`SELECT input_hash,token_id FROM okwhip_agent_owner_audit WHERE actor_id=? AND idempotency_key=?`, actorID, key)
	if err != nil {
		return false, 0, err
	}
	if row.IsEmpty() {
		return false, 0, nil
	}
	if row["input_hash"].String() != hash {
		return false, 0, ErrConflict
	}
	return true, row["token_id"].Int64(), nil
}
func ownerAudit(tx gdb.TX, actorID int64, key, hash, action string, tokenID int64) error {
	now := time.Now().Unix()
	_, err := tx.Exec(`INSERT INTO okwhip_agent_owner_audit(actor_id,idempotency_key,input_hash,action,token_id,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`, actorID, key, hash, action, tokenID, now, now)
	return err
}

func (s *Store) List(ctx context.Context, owner authz.Principal) ([]TokenMetadata, error) {
	if err := s.owner(ctx, owner, authz.AgentTokenList); err != nil {
		return nil, err
	}
	rows, err := s.DB.GetAll(ctx, `SELECT t.*,COALESCE((SELECT MAX(c.completed_at) FROM okwhip_agent_calls c WHERE c.token_id=t.id AND c.status='success'),0) AS last_used_at FROM okwhip_agent_tokens t ORDER BY (t.revoked_at=0) DESC,t.id DESC LIMIT 200`)
	if err != nil {
		return nil, ErrUnavailable
	}
	result := make([]TokenMetadata, 0, len(rows))
	for _, row := range rows {
		result = append(result, metadata(row))
	}
	return result, nil
}

func (s *Store) Revoke(ctx context.Context, owner authz.Principal, input RevokeInput) (RevokeResult, error) {
	if err := s.owner(ctx, owner, authz.AgentTokenRevoke); err != nil {
		return RevokeResult{}, err
	}
	if input.ID <= 0 || !input.Confirm || !validKey(input.IdempotencyKey) {
		return RevokeResult{}, ErrInvalid
	}
	var result RevokeResult
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(2026112909)`); err != nil {
			return err
		}
		replayed, tokenID, err := ownerReplay(tx, owner.AccountID, input.IdempotencyKey, inputDigest("revoke", input))
		if err != nil {
			return err
		}
		if replayed {
			result = RevokeResult{ID: tokenID, Revoked: true}
			return nil
		}
		row, err := tx.GetOne(`SELECT id FROM okwhip_agent_tokens WHERE id=? FOR UPDATE`, input.ID)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrInvalid
		}
		now := time.Now().Unix()
		if _, err = tx.Exec(`UPDATE okwhip_agent_tokens SET revoked_at=CASE WHEN revoked_at=0 THEN ? ELSE revoked_at END,updated_at=? WHERE id=?`, now, now, input.ID); err != nil {
			return err
		}
		result = RevokeResult{ID: input.ID, Revoked: true}
		return ownerAudit(tx, owner.AccountID, input.IdempotencyKey, inputDigest("revoke", input), "revoke", input.ID)
	})
	if err != nil {
		return RevokeResult{}, safeStorage(err)
	}
	return result, nil
}
