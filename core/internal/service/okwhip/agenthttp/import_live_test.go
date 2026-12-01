package agenthttp

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"

	"github.com/gogf/gf/v2/database/gdb"
)

type importLive struct {
	f        *httpFixture
	token    agent.IssuedToken
	strategy int64
}

func newImportLive(t *testing.T) importLive {
	f := sourcingFixture(t)
	for _, statement := range customerbatch.SchemaStatements() {
		f.exec(t, statement)
	}
	strategy := f.sourcingCall(t, string(authz.SourcingStrategiesCreate), sourcingconsole.StrategyCreateArgs{Name: "Synthetic customs strategy", Config: sourcingConfig(), IdempotencyKey: "import-live-strategy"})
	t.Setenv(authz.ImportMCPEnv, "true")
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "claude-import", Scopes: importScopes(), Confirm: true, IdempotencyKey: "synthetic-import-live"})
	if err != nil {
		t.Fatal(err)
	}
	return importLive{f: f, token: token, strategy: int64(strategy["id"].(float64))}
}

func (l importLive) commit(t *testing.T, key string) (int, map[string]any) {
	in := sourcing.ImportInput{StrategyID: l.strategy, StrategyVersion: 1, SourceKind: "customs", SourceName: "Synthetic licensed customs", TermsNote: "Synthetic fixture, no customer data", TermsConfirmed: true,
		Columns: []string{"Company", "Email", "Source"}, Mapping: map[string]int{"name": 0, "email": 1, "email_source_url": 2}, Rows: [][]string{{"Synthetic Importer " + key, "", ""}}, RetrievedAt: time.Now().Unix()}
	l.f.exec(t, `DELETE FROM okwhip_agent_limits`)
	return l.f.request(t, "POST", CallPath, l.token.Token, call(string(authz.SourcingImportCommit), sourcingconsole.ImportArgs{Import: in, IdempotencyKey: key}), nil)
}

func TestImportMCPIssuerDisabledRefusesCommit(t *testing.T) {
	l := newImportLive(t)
	if status, _ := l.commit(t, "import-live-ok-1"); status != 200 || l.f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 1 {
		t.Fatal("baseline commit", status)
	}
	l.f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, l.f.owner.AccountID)
	if status, _ := l.commit(t, "import-live-off-1"); status == 200 || l.f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 1 {
		t.Fatal("disabled issuer's token still imported", status)
	}
}

func TestImportMCPIssuerDemotedRefusesEvidence(t *testing.T) {
	l := newImportLive(t)
	if status, _ := l.commit(t, "import-live-ok-2"); status != 200 {
		t.Fatal("baseline commit", status)
	}
	company, _ := l.f.db.GetOne(context.Background(), `SELECT id,version FROM okwhip_sourcing_companies ORDER BY id LIMIT 1`)
	l.f.exec(t, `DELETE FROM account_role WHERE account_id=?`, l.f.owner.AccountID)
	l.f.exec(t, `DELETE FROM okwhip_agent_limits`)
	status, _ := l.f.request(t, "POST", CallPath, l.token.Token, call(string(authz.SourcingEvidenceAdd), sourcingconsole.EvidenceArgs{CompanyID: company["id"].Int64(), Version: company["version"].Int(),
		Evidence: sourcing.EvidenceInput{Field: "industry", Value: "Synthetic manufacturing", Kind: "web_page", SourceURL: "https://synthetic.example.com/about", RetrievedAt: time.Now().Unix(), Label: "fact", BasisEvidenceIDs: []int64{}}, IdempotencyKey: "import-live-evidence"}), nil)
	if status == 200 || l.f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence WHERE data->>'field'='industry'`) != 0 {
		t.Fatal("demoted issuer's token still wrote evidence", status)
	}
}

// A request already past its entry check waits on the native lock; the token
// is revoked through the formal API meanwhile. Releasing the lock must not
// commit the import.
func TestImportMCPRevokedWhileWaitingOnNativeLockDoesNotCommit(t *testing.T) {
	l := newImportLive(t)
	ctx := context.Background()
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- l.f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			// The native sourcing advisory lock (sourcing.sourcingLockID).
			if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, int64(0x4f4b5533535243)); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	result := make(chan int, 1)
	go func() {
		status, _ := l.commit(t, "import-live-race")
		result <- status
	}()
	deadline := time.Now().Add(5 * time.Second)
	for l.f.count(t, `SELECT COUNT(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("request never waited on the native lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := agent.NewStore(l.f.db).Revoke(ctx, l.f.owner, agent.RevokeInput{ID: l.token.ID, Confirm: true, IdempotencyKey: "synthetic-revoke-race"}); err != nil {
		t.Fatal("formal revoke", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if status := <-result; status == 200 || l.f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 0 {
		t.Fatal(fmt.Sprintf("import committed after revocation: status %d", status))
	}
}
