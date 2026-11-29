package agent

import (
	"context"
	"regexp"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/database/gdb"
)

var referencePattern = regexp.MustCompile(`^[A-Za-z0-9_:.-]{0,128}$`)

// ReserveCall persists an audit reservation before business work. Quota and
// audit are atomic; even scoped refusals and over-limit calls have safe records.
func (s *Store) ReserveCall(ctx context.Context, identity Identity, tool, inputHash string) (Call, error) {
	return s.reserveCallAt(ctx, identity, tool, inputHash, time.Now().Unix())
}

func (s *Store) reserveCallAt(ctx context.Context, identity Identity, tool, inputHash string, now int64) (Call, error) {
	if err := s.ready(); err != nil {
		return Call{}, err
	}
	if identity.Principal.Channel != "mcp" || identity.TokenID <= 0 || identity.TokenID != identity.Principal.TokenID || identity.ClientID != identity.Principal.ClientID || !clientPattern.MatchString(identity.ClientID) || !hashPattern.MatchString(inputHash) {
		return Call{}, ErrInvalid
	}
	action := authz.Action(tool)
	denied := authz.Authorize(ctx, s.DB, identity.Principal, action) != nil
	if !authz.IsAgentAction(action) {
		tool = "unknown"
		denied = true
	}
	var call Call
	var refusal error
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		window := now - now%60
		row, err := tx.GetOne(`INSERT INTO okwhip_agent_limits(client_id,window_start,request_count,created_at,updated_at) VALUES (?,?,1,?,?) ON CONFLICT(client_id,window_start) DO UPDATE SET request_count=okwhip_agent_limits.request_count+1,updated_at=EXCLUDED.updated_at WHERE okwhip_agent_limits.request_count<60 RETURNING request_count`, identity.ClientID, window, now, now)
		if err != nil {
			return err
		}
		status, completed := "started", int64(0)
		if row.IsEmpty() {
			status, completed, refusal = "rate_limited", now, ErrRateLimited
		} else if denied {
			status, completed, refusal = "denied", now, ErrForbidden
		}
		entry, err := tx.GetOne(`INSERT INTO okwhip_agent_calls(client_id,token_id,tool,input_hash,status,created_at,updated_at,completed_at) VALUES (?,?,?,?,?,?,?,?) RETURNING id`, identity.ClientID, identity.TokenID, tool, inputHash, status, now, now, completed)
		if err != nil {
			return err
		}
		call = Call{ID: entry["id"].Int64(), ClientID: identity.ClientID, TokenID: identity.TokenID, Tool: tool}
		return nil
	})
	if err != nil {
		return Call{}, safeStorage(err)
	}
	return call, refusal
}

// FinishTx is installed as the suppression AfterTx hook, including idempotent
// replays, so audit completion and the business result share their COMMIT.
func FinishTx(ctx context.Context, tx gdb.TX, call Call, resultRef string) error {
	if call.ID <= 0 || !referencePattern.MatchString(resultRef) {
		return ErrInvalid
	}
	now := time.Now().Unix()
	result, err := tx.Exec(`UPDATE okwhip_agent_calls SET status='success',result_ref=?,completed_at=?,updated_at=? WHERE id=? AND client_id=? AND token_id=? AND tool=? AND status='started'`, resultRef, now, now, call.ID, call.ClientID, call.TokenID, call.Tool)
	if err != nil {
		return ErrUnavailable
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ErrUnavailable
	}
	if count != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) CompleteRead(ctx context.Context, call Call, resultRef string) error {
	if err := s.ready(); err != nil {
		return err
	}
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return FinishTx(ctx, tx, call, resultRef) })
	if err != nil {
		return safeStorage(err)
	}
	return nil
}

func (s *Store) FailCall(ctx context.Context, call Call, code string) error {
	if err := s.ready(); err != nil {
		return err
	}
	switch code {
	case "DISABLED", "UNAUTHORIZED", "FORBIDDEN", "INVALID_ARGUMENT", "CONFLICT", "UNAVAILABLE", "RATE_LIMITED":
	default:
		code = "UNAVAILABLE"
	}
	now := time.Now().Unix()
	_, err := s.DB.Exec(ctx, `UPDATE okwhip_agent_calls SET status='failed',result_ref=?,completed_at=?,updated_at=? WHERE id=? AND client_id=? AND token_id=? AND tool=? AND status='started'`, code, now, now, call.ID, call.ClientID, call.TokenID, call.Tool)
	if err != nil {
		return ErrUnavailable
	}
	return nil
}
