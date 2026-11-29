package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestUMCallAuditRateLimitIsDurableAtomicAndConcurrent(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	identity := f.identity(t, f.issue(t, "codex-desktop"))
	now := time.Now().Unix()
	var accepted, limited, bad atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 80; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := NewStore(f.db).reserveCallAt(ctx, identity, "suppression_check", digest([]byte("{}")), now)
			switch {
			case err == nil:
				accepted.Add(1)
			case errors.Is(err, ErrRateLimited):
				limited.Add(1)
			default:
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 60 || limited.Load() != 20 || bad.Load() != 0 {
		t.Fatal("cross-instance quota", accepted.Load(), limited.Load(), bad.Load())
	}
	row, err := f.db.GetOne(ctx, `SELECT request_count FROM okwhip_agent_limits WHERE client_id='codex-desktop'`)
	if err != nil || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='started'`) != 60 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='rate_limited'`) != 20 || row["request_count"].Int() != 60 {
		t.Fatal("rate or audit count", row, err)
	}
	if _, err := f.store.reserveCallAt(ctx, identity, "suppression_check", digest([]byte("{}")), now+60); err != nil {
		t.Fatal("new minute", err)
	}
}

func TestUMCallAuditFailurePreventsQuotaAndBusinessWrites(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	identity := f.identity(t, f.issue(t, "codex-desktop"))
	f.exec(t, `ALTER TABLE okwhip_agent_calls RENAME TO calls_offline`)
	if call, err := f.store.ReserveCall(ctx, identity, "suppression_check", digest([]byte("{}"))); !errors.Is(err, ErrUnavailable) || call.ID != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_limits`) != 0 {
		t.Fatal("reservation partially committed", err)
	}
	f.exec(t, `ALTER TABLE calls_offline RENAME TO okwhip_agent_calls`)
	call, err := f.store.ReserveCall(ctx, identity, "suppression_add", digest([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TABLE synthetic_business(id BIGSERIAL PRIMARY KEY,value TEXT)`)
	f.exec(t, `ALTER TABLE okwhip_agent_calls RENAME TO calls_offline`)
	err = f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`INSERT INTO synthetic_business(value) VALUES ('synthetic')`); err != nil {
			return err
		}
		return FinishTx(ctx, tx, call, "suppression:1")
	})
	if !errors.Is(err, ErrUnavailable) || f.count(t, `SELECT COUNT(*) FROM synthetic_business`) != 0 {
		t.Fatal("business survived audit failure", err)
	}
	f.exec(t, `ALTER TABLE calls_offline RENAME TO okwhip_agent_calls`)
	if err := f.store.FailCall(ctx, call, "SQL raw sensitive detail"); err != nil {
		t.Fatal(err)
	}
	row, err := f.db.GetOne(ctx, `SELECT status,result_ref FROM okwhip_agent_calls WHERE id=?`, call.ID)
	if err != nil || row["status"].String() != "failed" || row["result_ref"].String() != "UNAVAILABLE" {
		t.Fatal("unsafe failure", row, err)
	}
}

func TestUMCallCommitFailureRollsBackBusinessAndCompletion(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	identity := f.identity(t, f.issue(t, "claude-desktop"))
	call, err := f.store.ReserveCall(ctx, identity, "suppression_add", digest([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TABLE synthetic_business(id BIGSERIAL PRIMARY KEY,value TEXT)`)
	f.exec(t, `CREATE FUNCTION reject_completed_call() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN IF NEW.status='success' THEN RAISE EXCEPTION 'synthetic deferred audit rejection'; END IF; RETURN NEW; END $$`)
	f.exec(t, `CREATE CONSTRAINT TRIGGER reject_audit_commit AFTER UPDATE ON okwhip_agent_calls DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_completed_call()`)
	run := func() error {
		return f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			if _, err := tx.Exec(`INSERT INTO synthetic_business(value) VALUES ('synthetic')`); err != nil {
				return err
			}
			return FinishTx(ctx, tx, call, "suppression:1")
		})
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "synthetic deferred audit rejection") {
		t.Fatal("COMMIT fault not reached", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM synthetic_business`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='started'`) != 1 {
		t.Fatal("partial COMMIT")
	}
	f.exec(t, `DROP TRIGGER reject_audit_commit ON okwhip_agent_calls`)
	if err := run(); err != nil {
		t.Fatal("repaired retry", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM synthetic_business`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='success'`) != 1 {
		t.Fatal("retry not committed")
	}
	if err := f.store.FailCall(ctx, call, "UNAVAILABLE"); err != nil {
		t.Fatal(err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='success'`) != 1 {
		t.Fatal("late failure overwrote committed success")
	}
}

func TestUMReadCompletionSafeRefAndDeniedCallsAreAudited(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	issued := f.issue(t, "codex-desktop")
	identity := f.identity(t, issued)
	for _, tool := range []string{"suppression_remove", "token_mint", "sensitive@example.invalid"} {
		call, err := f.store.ReserveCall(ctx, identity, tool, digest([]byte("{}")))
		if !errors.Is(err, ErrForbidden) || call.Tool != "unknown" {
			t.Fatal("closed tool audit", tool, err)
		}
	}
	call, err := f.store.ReserveCall(ctx, identity, "get_task_overview", digest([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteRead(ctx, call, "person@example.invalid"); !errors.Is(err, ErrInvalid) {
		t.Fatal("private result reference", err)
	}
	if err := f.store.CompleteRead(ctx, call, fmt.Sprintf("summary:%d", call.ID)); err != nil {
		t.Fatal(err)
	}
	list, err := f.store.List(ctx, f.owner)
	if err != nil || len(list) != 1 || list[0].LastUsedAt <= 0 {
		t.Fatal("verified last successful call", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='denied' AND tool='unknown'`) != 3 {
		t.Fatal("denied audit")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='["suppression_check"]' WHERE id=?`, issued.ID)
	if _, err := f.store.ReserveCall(ctx, identity, "suppression_add", digest([]byte("{}"))); !errors.Is(err, ErrForbidden) {
		t.Fatal("live scope on call", err)
	}
}
