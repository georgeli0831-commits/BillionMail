package agenthttp

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestMCPLocalExecuteFailureCleanupSharesOuterDeadline(t *testing.T) {
	f, _, identity := localSearchFixture(t)
	// A missing broker configuration deterministically refuses the real service
	// before any network, after our conservative attempt reservation.
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "")
	if _, err := sourcingsearch.SetLocalSearchConfig(true, "synthetic-brave-cleanup-only", "brave"); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE FUNCTION delay_failed_agent_call() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN IF NEW.status='failed' THEN PERFORM pg_sleep(2); END IF; RETURN NEW; END $$`)
	f.exec(t, `CREATE TRIGGER delay_failed_agent_call BEFORE UPDATE ON okwhip_agent_calls FOR EACH ROW EXECUTE FUNCTION delay_failed_agent_call()`)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	raw := json.RawMessage(`{"provider":"brave","query":"synthetic","count":1,"confirm":true,"request_id":"synthetic-cleanup-bounded"}`)
	started := time.Now()
	result, err := execute(ctx, f.db, identity, string(authz.SourcingSearchPreview), raw)
	if err == nil || result != nil || time.Since(started) > time.Second {
		t.Fatal("outer execute added an uncancelled failure-cleanup budget", time.Since(started), err)
	}
	row, err := f.db.GetOne(context.Background(), `SELECT request_count FROM okwhip_agent_search_daily WHERE client_id=?`, identity.ClientID)
	if err != nil || row.IsEmpty() || row["request_count"].Int() != 1 {
		t.Fatal("bounded cleanup lost the conservative reservation", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE client_id=? AND status='started'`, identity.ClientID) != 1 {
		t.Fatal("cancelled cleanup claimed a final/successful audit state")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("blocking failure cleanup did not reach the shared deadline")
	}
}
