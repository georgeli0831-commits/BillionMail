package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gogf/gf/v2/database/gdb"
)

const aiLock int64 = 0x4f4b55354149
const actionStart authz.Action = "sourcing_ai_start"
const actionGet authz.Action = "sourcing_ai_get"
const actionResult authz.Action = "sourcing_ai_result"
const actionCancel authz.Action = "sourcing_ai_cancel"

var runPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type companySnapshot struct {
	ID           int64
	Version      int
	Name, Domain string
}
type job struct {
	Run       Run
	Input     StartInput
	Strategy  sourcing.Strategy
	Companies []companySnapshot
	Principal authz.Principal
	Actor     sourcing.Actor
	WorkerID  string
}

func encode(v any) string { raw, _ := json.Marshal(v); return string(raw) }
func hash(v any) string   { sum := sha256.Sum256([]byte(encode(v))); return hex.EncodeToString(sum[:]) }
func randomID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", ErrUnavailable
	}
	return hex.EncodeToString(raw), nil
}
func cutBytes(v string, max int) string {
	if len(v) <= max {
		return v
	}
	v = v[:max]
	for !utf8.ValidString(v) {
		v = v[:len(v)-1]
	}
	return v
}
func bounded(v string, min, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) >= min && utf8.RuneCountInString(v) <= max && !strings.ContainsRune(v, 0)
}
func runFromRow(row gdb.Record) (Run, error) {
	if row.IsEmpty() {
		return Run{}, ErrNotFound
	}
	var run Run
	if json.Unmarshal(row["data"].Bytes(), &run) != nil || json.Unmarshal(row["budget"].Bytes(), &run.Budget) != nil {
		return Run{}, ErrUnavailable
	}
	run.Version = row["version"].Int()
	run.Status = row["status"].String()
	run.UpdatedAt = row["updated_at"].Int64()
	return run, nil
}
func (s *Store) authorizeRun(ctx context.Context, p authz.Principal, action authz.Action) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.authorize(ctx, p, action)
}
func access(row gdb.Record, p authz.Principal) bool {
	if p.Channel == "ui" {
		return true
	}
	var original authz.Principal
	return json.Unmarshal(row["principal"].Bytes(), &original) == nil && p.Channel == "mcp" && p.ClientID != "" && p.ClientID == original.ClientID
}

// readAccess adds delegated owner read for get/result only: an MCP token may
// read a task its issuing owner started in the UI. Cancel and every other
// action keep the same-client rule in access.
func (s *Store) readAccess(ctx context.Context, row gdb.Record, p authz.Principal, a authz.Action) bool {
	if access(row, p) {
		return true
	}
	if a != actionGet && a != actionResult {
		return false
	}
	var original authz.Principal
	return json.Unmarshal(row["principal"].Bytes(), &original) == nil && authz.DelegatedOwnerRead(ctx, s.DB, p, original)
}
func (s *Store) mutate(ctx context.Context, action string, input any, p authz.Principal, actor sourcing.Actor, fn func(context.Context, gdb.TX) (Run, error)) (Run, error) {
	var result Run
	if actor.ID != p.AccountID || actor.ID <= 0 || !bounded(actor.Label, 1, 128) || !bounded(actor.Source, 1, 32) || !bounded(actor.IdempotencyKey, 8, 128) || p.Channel == "mcp" && actor.AfterTx == nil {
		return result, ErrInvalid
	}
	inputHash := hash(struct {
		Action, Client, Source string
		Input                  any
	}{action, p.ClientID, actor.Source, input})
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, aiLock); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_sourcing_ai_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !row.IsEmpty() {
			if row["input_hash"].String() != inputHash {
				return ErrConflict
			}
			if json.Unmarshal(row["result"].Bytes(), &result) != nil {
				return ErrUnavailable
			}
		} else {
			result, err = fn(ctx, tx)
			if err != nil {
				return err
			}
			now := time.Now().Unix()
			if _, err = tx.Exec(`INSERT INTO okwhip_sourcing_ai_audit(action,actor_id,actor_label,idempotency_key,input_hash,result,created_at,updated_at) VALUES(?,?,?,?,?,CAST(? AS JSONB),?,?)`, action, actor.ID, actor.Label, actor.IdempotencyKey, inputHash, encode(result), now, now); err != nil {
				return err
			}
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, result)
		}
		return nil
	})
	if err != nil {
		return Run{}, err
	}
	return result, nil
}
