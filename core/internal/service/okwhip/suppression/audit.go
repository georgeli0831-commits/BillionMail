package suppression

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) mutate(ctx context.Context, action string, input interface{}, actor Actor, run func(gdb.TX) (Result, error)) (Result, error) {
	if actor.ID <= 0 || len(actor.IdempotencyKey) < 8 || len(actor.IdempotencyKey) > 128 || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return Result{}, &ValidationError{"valid actor and idempotency_key (8–128 bytes) are required"}
	}
	if actor.Label != "" && !validAgentLabel(actor.Label) {
		return Result{}, &ValidationError{"invalid trusted actor label"}
	}
	if s == nil || s.DB == nil {
		return Result{}, errors.New("missing suppression database")
	}
	encoded, err := json.Marshal(struct {
		Action string
		Input  interface{}
	}{action, input})
	if err != nil {
		return Result{}, err
	}
	hash := sha256.Sum256(encoded)
	inputHash := hex.EncodeToString(hash[:])
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result Result
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := acquire(ctx, tx, true); err != nil {
			return err
		}
		previous, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_suppression_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !previous.IsEmpty() {
			if previous["input_hash"].String() != inputHash {
				return &ValidationError{"idempotency_key was already used for different input"}
			}
			if err := json.Unmarshal(previous["result"].Bytes(), &result); err != nil {
				return err
			}
			return afterMutation(ctx, tx, actor, result)
		}
		if action == "import_d1" {
			prior, err := tx.GetOne(`SELECT id FROM okwhip_suppression_audit WHERE action='import_d1'`)
			if err != nil {
				return err
			}
			if !prior.IsEmpty() {
				return &ValidationError{"the one-time D1 import has already completed"}
			}
		}
		result, err = run(tx)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		_, err = tx.Exec(`INSERT INTO okwhip_suppression_audit(action,actor_id,idempotency_key,input_hash,result,created_at,updated_at)
 VALUES (?,?,?,?,CAST(? AS JSONB),?,?)`, action, actor.ID, actor.IdempotencyKey, inputHash, string(payload), now, now)
		if err != nil {
			return err
		}
		return afterMutation(ctx, tx, actor, result)
	})
	// A failed/uncertain commit must never be represented as a successful mutation.
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func afterMutation(ctx context.Context, tx gdb.TX, actor Actor, result Result) error {
	if actor.AfterTx != nil {
		return actor.AfterTx(ctx, tx, result)
	}
	return nil
}

func validAgentLabel(label string) bool {
	if !strings.HasPrefix(label, "agent:") {
		return false
	}
	client := strings.TrimPrefix(label, "agent:")
	if len(client) == 0 || len(client) > 32 || client[0] < 'a' || client[0] > 'z' {
		return false
	}
	for _, char := range client {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '_' && char != '-' {
			return false
		}
	}
	return true
}
