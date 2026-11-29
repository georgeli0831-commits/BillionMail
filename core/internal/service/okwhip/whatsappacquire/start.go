package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

func (s *Store) Start(ctx context.Context, input StartInput, limit int, actor sourcing.Actor) (Page, error) {
	if err := s.ready(); err != nil {
		return Page{}, err
	}
	input = normalize(input)
	if err := validInput(input, limit, actor); err != nil {
		return Page{}, err
	}
	inputHash := digest(struct {
		Input  StartInput
		Limit  int
		Source string
	}{input, limit, actor.Source})
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	var result Page
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, acquireLockID); err != nil {
			return err
		}
		prior, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_whatsapp_acquire_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !prior.IsEmpty() {
			if prior["input_hash"].String() != inputHash {
				return ErrConflict
			}
			if err := json.Unmarshal(prior["result"].Bytes(), &result); err != nil {
				return err
			}
		} else {
			run, hits, err := scanRun(ctx, tx, input, limit)
			if err != nil {
				return err
			}
			secret, err := randomHex(32)
			if err != nil {
				return err
			}
			if err := saveRun(tx, run, hits, secret); err != nil {
				return err
			}
			result = pageOf(run, hits, 0, limit, secret)
			now := time.Now().Unix()
			if _, err := tx.Exec(`INSERT INTO okwhip_whatsapp_acquire_audit(actor_id,actor_label,source,idempotency_key,input_hash,result,created_at,updated_at) VALUES (?,?,?,?,?,CAST(? AS JSONB),?,?)`, actor.ID, actor.Label, actor.Source, actor.IdempotencyKey, inputHash, encoded(result), now, now); err != nil {
				return err
			}
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, result)
		}
		return nil
	})
	if err != nil {
		return Page{}, err
	}
	return result, nil
}
