package agenthttp

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"

	"github.com/gogf/gf/v2/database/gdb"
)

// Acquisition writes re-check the managed token and its issuer inside the
// business transaction (managedLiveTx). Rules-only screening keeps these
// tests free of fetches, models and providers.
func acquisitionLive(t *testing.T) (*httpFixture, agent.IssuedToken, func(string) int) {
	f := aiHTTPFixture(t, true)
	start := seedAIHTTP(t, f)
	start.Input.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	t.Setenv(authz.AcquisitionMCPEnv, "true")
	token := acquisitionToken(t, f, "claude-acquire")
	screen := func(key string) int {
		f.exec(t, `DELETE FROM okwhip_agent_limits`)
		status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingAIStart), sourcingconsole.AIStartArgs{Input: start.Input, IdempotencyKey: key}), nil)
		if status != 200 {
			t.Log(key, status, body["error"])
		}
		return status
	}
	return f, token, screen
}

func TestAcquisitionMCPIssuerDisabledRefusesWrite(t *testing.T) {
	f, _, screen := acquisitionLive(t)
	if screen("acq-live-ok-0001") != 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 1 {
		t.Fatal("baseline screening start")
	}
	f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, f.owner.AccountID)
	if status := screen("acq-live-off-0001"); status == 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 1 {
		t.Fatal("disabled issuer's acquisition token still wrote", status)
	}
}

func TestAcquisitionMCPIssuerDemotedRefusesWrite(t *testing.T) {
	f, _, screen := acquisitionLive(t)
	f.exec(t, `DELETE FROM account_role WHERE account_id=?`, f.owner.AccountID)
	if status := screen("acq-live-demoted1"); status == 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 {
		t.Fatal("demoted issuer's acquisition token still wrote", status)
	}
}

func TestAcquisitionMCPRevokedWhileWaitingOnNativeLockDoesNotCommit(t *testing.T) {
	acquisitionChangeWhileLocked(t, func(f *httpFixture, token agent.IssuedToken) {
		if _, err := agent.NewStore(f.db).Revoke(context.Background(), f.owner, agent.RevokeInput{ID: token.ID, Confirm: true, IdempotencyKey: "synthetic-revoke-acq"}); err != nil {
			t.Fatal("formal revoke", err)
		}
	})
}

// The native start re-authorizes the token itself, but not its issuer; this
// is the case only the in-transaction managed check closes.
func TestAcquisitionMCPIssuerDemotedWhileWaitingOnNativeLockDoesNotCommit(t *testing.T) {
	acquisitionChangeWhileLocked(t, func(f *httpFixture, _ agent.IssuedToken) {
		f.exec(t, `DELETE FROM account_role WHERE account_id=?`, f.owner.AccountID)
	})
}

func acquisitionChangeWhileLocked(t *testing.T, change func(*httpFixture, agent.IssuedToken)) {
	f, token, screen := acquisitionLive(t)
	ctx := context.Background()
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			// The native AI advisory lock (sourcingai.aiLock).
			if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, int64(0x4f4b55354149)); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	result := make(chan int, 1)
	go func() { result <- screen("acq-live-race-001") }()
	deadline := time.Now().Add(5 * time.Second)
	for f.count(t, `SELECT COUNT(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("request never waited on the native lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	change(f, token)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if status := <-result; status == 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 {
		t.Fatal(fmt.Sprintf("acquisition run committed after the change: status %d", status))
	}
}
