package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const workspaceLock int64 = 0x4f4b57315741

func encode(input any) string { raw, _ := json.Marshal(input); return string(raw) }
func hash(input any) string {
	sum := sha256.Sum256([]byte(encode(input)))
	return hex.EncodeToString(sum[:])
}

// The same trusted Actor used by sourcing is supplied by UI/MCP adapters. MCP
// mutations require their audit completion hook; the package never infers owner
// authority or channel consent from a user-provided JSON field.
func (s *Store) mutate(ctx context.Context, action string, input any, actor sourcing.Actor, run func(context.Context, gdb.TX) (Mutation, error)) (Mutation, error) {
	if err := s.ready(); err != nil {
		return Mutation{}, err
	}
	if actor.ID <= 0 || !bounded(actor.Label, 1, 128) || !bounded(actor.Source, 1, 32) || !bounded(actor.IdempotencyKey, 8, 128) || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey || strings.HasPrefix(actor.Source, "mcp") && (actor.Owner || actor.AfterTx == nil) {
		return Mutation{}, ErrInvalid
	}
	inputHash := hash(struct {
		Action, Source string
		Input          any
	}{action, actor.Source, input})
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var result Mutation
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, workspaceLock); err != nil {
			return err
		}
		prior, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_whatsapp_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !prior.IsEmpty() {
			if prior["input_hash"].String() != inputHash {
				return ErrConflict
			}
			if json.Unmarshal(prior["result"].Bytes(), &result) != nil {
				return ErrUnavailable
			}
		} else {
			result, err = run(ctx, tx)
			if err != nil {
				return err
			}
			now := time.Now().Unix()
			if _, err := tx.Exec(`INSERT INTO okwhip_whatsapp_audit(action,actor_id,actor_label,source,idempotency_key,input_hash,result,created_at,updated_at) VALUES (?,?,?,?,?,?,CAST(? AS JSONB),?,?)`, action, actor.ID, actor.Label, actor.Source, actor.IdempotencyKey, inputHash, encode(result), now, now); err != nil {
				return err
			}
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, result)
		}
		return nil
	})
	if err != nil {
		return Mutation{}, safeError(err)
	}
	return result, nil
}

func eventTx(tx gdb.TX, identityID int64, kind string, input NoteInput, related int64, actor sourcing.Actor) (int64, error) {
	now := time.Now().Unix()
	row, err := tx.GetOne(`INSERT INTO okwhip_whatsapp_events(identity_id,kind,source,actor,direction,text,related_id,occurred_at,created_at,updated_at) VALUES (?,?,'manual',?,?,?,?,?,?,?) RETURNING id`, identityID, kind, actor.Label, input.Direction, input.Text, related, input.OccurredAt, now, now)
	if err != nil {
		return 0, err
	}
	return row["id"].Int64(), nil
}

func bumpIdentity(tx gdb.TX, id int64) error {
	_, err := tx.Exec(`UPDATE okwhip_whatsapp_identities SET version=version+1,updated_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}
