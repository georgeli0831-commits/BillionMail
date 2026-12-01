package customeraudit

// Okwhip modification, 2026-12-01: MCP execution contract (Spec D5). A run
// created through MCP is bound to the token that created it; the MCP adapter
// only lets that token step, cancel, suggest, decide, clean or undo inside its
// own runs. The limits below are hard: they are not configurable through MCP.

import (
	"context"
	"errors"
	"regexp"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	MCPMaxRunsPerToken = 3
	MCPMaxRunRows      = 5000
	MCPAIBudgetCalls   = 20
	MCPAIBudgetTokens  = 60000
)

// ErrLimit means a hard MCP limit was reached; nothing was committed.
var ErrLimit = errors.New("超出 MCP 令牌的审查限额")

var originClientPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

type Origin struct {
	ClientID string
	TokenID  int64
}

func (o Origin) valid() bool { return o.TokenID > 0 && originClientPattern.MatchString(o.ClientID) }

// CreateRunFor creates a run for an MCP token: never a full scan, at most
// MCPMaxRunsPerToken runs per token and MCPMaxRunRows frozen rows, with the
// smaller MCP AI budget. Replaying the same key returns the same run.
func (s *Store) CreateRunFor(ctx context.Context, actor int64, scope Scope, key string, origin Origin) (Run, error) {
	return s.createRun(ctx, actor, scope, key, &origin)
}

// RunOfFinding and RunOfAction resolve the run an MCP call would touch, so the
// adapter can refuse anything outside the token's own runs.
func (s *Store) RunOfFinding(ctx context.Context, findingID int64) (Run, error) {
	v, err := s.DB.GetValue(ctx, `SELECT run_id FROM okwhip_customer_audit_findings WHERE id=?`, findingID)
	if err != nil {
		return Run{}, err
	}
	if v.Int64() <= 0 {
		return Run{}, ErrNotFound
	}
	return s.GetRun(ctx, v.Int64())
}

func (s *Store) RunOfAction(ctx context.Context, actionID int64) (Run, error) {
	v, err := s.DB.GetValue(ctx, `SELECT f.run_id FROM okwhip_customer_audit_actions a JOIN okwhip_customer_audit_findings f ON f.id=a.finding_id WHERE a.id=?`, actionID)
	if err != nil {
		return Run{}, err
	}
	if v.Int64() <= 0 {
		return Run{}, ErrNotFound
	}
	return s.GetRun(ctx, v.Int64())
}

// TokenActorCheck is the write-transaction check for MCP execution: the
// issuing owner is still a live administrator and the token is still live.
// Both are share-locked until commit, so a revocation or demotion committed
// first is seen here and one started later waits for this transaction.
func TokenActorCheck(origin Origin) func(tx gdb.TX, actor int64) error {
	return func(tx gdb.TX, actor int64) error {
		if err := liveAdminTx(tx, actor); err != nil {
			return err
		}
		subject, err := tx.GetOne(`SELECT account_id FROM okwhip_agent_tokens WHERE id=? AND client_id=? AND revoked_at=0 AND expires_at>? FOR SHARE`,
			origin.TokenID, origin.ClientID, time.Now().Unix())
		if err != nil {
			return err
		}
		if subject.IsEmpty() {
			return ErrActor
		}
		if err := authz.LockActiveAgentTx(tx, subject["account_id"].Int64()); err != nil {
			if errors.Is(err, authz.ErrActionDenied) {
				return ErrActor
			}
			return err
		}
		return nil
	}
}
