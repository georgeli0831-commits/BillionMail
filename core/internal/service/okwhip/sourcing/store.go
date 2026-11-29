package sourcing

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const sourcingLockID int64 = 0x4f4b5533535243

func (s *Store) ready() error {
	if !Enabled() {
		return ErrDisabled
	}
	if err := ValidateConfig(); err != nil {
		return err
	}
	if s == nil || s.DB == nil {
		return errors.New("missing sourcing database")
	}
	return nil
}

func validPage(limit, offset int) error {
	if limit < 1 || limit > 50 || offset < 0 || offset > 1000000 {
		return invalid("invalid pagination")
	}
	return nil
}

func marshal(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func payloadHash(input any) string {
	hash := sha256.Sum256([]byte(marshal(input)))
	return hex.EncodeToString(hash[:])
}

// The shared suppression lock is always first. The sourcing advisory lock
// serializes idempotency and cross-candidate approval of the same group/email.
func mutate[T any](ctx context.Context, s *Store, action string, input any, actor Actor, run func(context.Context, gdb.TX) (T, error)) (T, error) {
	var result T
	if err := s.ready(); err != nil {
		return result, err
	}
	if actor.ID <= 0 || !bounded(actor.Label, 1, 128) || !bounded(actor.Source, 1, 32) || !bounded(actor.IdempotencyKey, 8, 128) || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return result, invalid("valid trusted actor and idempotency key required")
	}
	inputHash := payloadHash(struct {
		Action string
		Source string
		Input  any
	}{action, actor.Source, input})
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Ctx(ctx).Exec(`SELECT pg_advisory_xact_lock(?)`, sourcingLockID); err != nil {
			return err
		}
		previous, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_sourcing_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !previous.IsEmpty() {
			if previous["input_hash"].String() != inputHash {
				return ErrConflict
			}
			if err := json.Unmarshal(previous["result"].Bytes(), &result); err != nil {
				return err
			}
		} else {
			result, err = run(ctx, tx)
			if err != nil {
				return err
			}
			now := time.Now().Unix()
			_, err = tx.Exec(`INSERT INTO okwhip_sourcing_audit(action,actor_id,actor_label,source,idempotency_key,input_hash,result,created_at,updated_at)
 VALUES (?,?,?,?,?,?,CAST(? AS JSONB),?,?)`, action, actor.ID, actor.Label, actor.Source, actor.IdempotencyKey, inputHash, marshal(result), now, now)
			if err != nil {
				return err
			}
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, result)
		}
		return nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func existingGroup(ctx context.Context, tx gdb.TX, groupID int64) error {
	row, err := tx.Ctx(ctx).GetOne(`SELECT id FROM bm_contact_groups WHERE id=? FOR SHARE`, groupID)
	if err != nil {
		return err
	}
	if row.IsEmpty() {
		return invalid("selected contact group no longer exists")
	}
	return nil
}
