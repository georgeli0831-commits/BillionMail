package agent

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func searchIdentity(t *testing.T, f *agentFixture, client string) Identity {
	t.Helper()
	for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED"} {
		t.Setenv(flag, "true")
	}
	issued, err := f.store.Issue(context.Background(), f.owner, IssueInput{ClientID: client, Scopes: []string{string(authz.SourcingSearchConfigStatus), string(authz.SourcingSearchPreview)}, Confirm: true, IdempotencyKey: "search-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	return f.identity(t, issued)
}

func TestMCPPreviewBudgetAtomicDailyAndDedup(t *testing.T) {
	f := newAgentFixture(t)
	identity := searchIdentity(t, f, "codex-search")
	t.Setenv(SearchDailyLimitEnv, "5")
	ctx := context.Background()
	now := time.Now().Unix()
	var accepted, limited, bad atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			call, err := f.store.ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), digest([]byte("synthetic query")))
			if err == nil {
				err = f.store.reserveSearchAt(ctx, identity.Principal, call, fmt.Sprintf("synthetic-request-%02d", i), "brave", digest([]byte("synthetic query")), now)
			}
			switch {
			case err == nil:
				accepted.Add(1)
			case errors.Is(err, ErrRateLimited):
				limited.Add(1)
			default:
				bad.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 5 || limited.Load() != 11 || bad.Load() != 0 {
		t.Fatalf("atomic daily budget accepted=%d limited=%d unexpected=%d", accepted.Load(), limited.Load(), bad.Load())
	}
	budget, err := f.store.searchBudgetAt(ctx, identity.ClientID, now)
	if err != nil || budget.Used != 5 || budget.Remaining != 0 || budget.Limit != 5 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 16 {
		t.Fatal("durable metadata budget", budget, err)
	}
	call, err := f.store.ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), digest([]byte("different synthetic query")))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.store.reserveSearchAt(ctx, identity.Principal, call, "synthetic-request-00", "hunter", digest([]byte("changed")), now+86400); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate survived provider/date/argument change", err)
	}
	if err = f.store.reserveSearchAt(ctx, identity.Principal, call, "synthetic-next-day", "hunter", digest([]byte("new")), now+86400); err != nil {
		t.Fatal("UTC daily reset", err)
	}
	other := searchIdentity(t, f, "claude-search")
	call, err = f.store.ReserveCall(ctx, other, string(authz.SourcingSearchPreview), digest([]byte("synthetic")))
	if err != nil || f.store.reserveSearchAt(ctx, other.Principal, call, "synthetic-request-00", "serper", digest([]byte("synthetic")), now) != nil {
		t.Fatal("clients did not receive independent budget", err)
	}
}

func TestMCPPreviewConcurrentDuplicateAndUnavailableFailClosed(t *testing.T) {
	f := newAgentFixture(t)
	identity := searchIdentity(t, f, "codex-search")
	ctx := context.Background()
	call, err := f.store.ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), digest([]byte("synthetic")))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "0", "-1", "101", " 5", "05", "true"} {
		t.Setenv(SearchDailyLimitEnv, value)
		if err = f.store.ReserveSearchAttempt(ctx, identity.Principal, call, "synthetic-unique", "brave", digest([]byte("synthetic"))); !errors.Is(err, ErrUnavailable) {
			t.Fatal("unsafe missing or malformed budget", value, err)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 0 {
		t.Fatal("disabled budget created an attempt")
	}
	t.Setenv(SearchDailyLimitEnv, "5")
	var accepted, conflict atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := NewStore(f.db).ReserveSearchAttempt(ctx, identity.Principal, call, "synthetic-unique", "exa", digest([]byte("synthetic")))
			if err == nil {
				accepted.Add(1)
			} else if errors.Is(err, ErrConflict) {
				conflict.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 || conflict.Load() != 7 {
		t.Fatal("concurrent dedup", accepted.Load(), conflict.Load())
	}
	f.exec(t, `ALTER TABLE okwhip_agent_search_daily RENAME TO quota_offline`)
	if err = f.store.ReserveSearchAttempt(ctx, identity.Principal, call, "synthetic-failed-quota", "tavily", digest([]byte("synthetic"))); !errors.Is(err, ErrUnavailable) || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 1 {
		t.Fatal("storage fault committed partial reservation", err)
	}
}

func TestMCPPreviewMigrationPreservesLegacyTokensAndAudit(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	legacy := f.issue(t, "codex-desktop")
	identity := f.identity(t, legacy)
	if _, err := f.store.ReserveCall(ctx, identity, "suppression_check", digest([]byte("legacy-synthetic"))); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DROP TABLE okwhip_agent_search_attempts,okwhip_agent_search_daily`)
	before, _ := f.db.GetValue(ctx, `SELECT scopes::text FROM okwhip_agent_tokens WHERE id=?`, legacy.ID)
	for i := 0; i < 2; i++ {
		if err := f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return InitializeTx(ctx, tx) }); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := f.db.GetValue(ctx, `SELECT scopes::text FROM okwhip_agent_tokens WHERE id=?`, legacy.ID)
	if before.String() != after.String() || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_owner_audit`) != 1 {
		t.Fatal("additive migration changed legacy data")
	}
	search := searchIdentity(t, f, "codex-search")
	if authz.Authorize(ctx, f.db, identity.Principal, authz.SourcingSearchPreview) == nil || authz.Authorize(ctx, f.db, search.Principal, authz.SuppressionCheck) == nil || authz.Authorize(ctx, f.db, identity.Principal, authz.SuppressionCheck) != nil {
		t.Fatal("bidirectional scope isolation or legacy preservation failed")
	}
}
