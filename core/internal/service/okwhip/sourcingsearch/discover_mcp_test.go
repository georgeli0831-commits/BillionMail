package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestDiscoveryPostgresMCPAuditAndLiveScopeRevocation(t *testing.T) {
	f := newDiscoveryFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	exec(t, f.store.DB, `CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INT)`)
	exec(t, f.store.DB, `CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT,status INT)`)
	exec(t, f.store.DB, `CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`)
	exec(t, f.store.DB, `INSERT INTO account VALUES(1,1)`)
	exec(t, f.store.DB, `INSERT INTO role VALUES(1,'agent',1)`)
	exec(t, f.store.DB, `INSERT INTO account_role VALUES(1,1)`)
	for _, sql := range agent.SchemaStatements() {
		exec(t, f.store.DB, sql)
	}
	scopes := []string{string(discoveryStartAction), string(discoveryGetAction)}
	exec(t, f.store.DB, `INSERT INTO okwhip_agent_tokens(id,client_id,account_id,verifier,scopes,expires_at,created_at,updated_at) VALUES(1,'synthetic-desktop',1,?,CAST(? AS JSONB),?,?,?)`, strings.Repeat("a", 64), encoded(scopes), time.Now().Add(time.Hour).Unix(), time.Now().Unix(), time.Now().Unix())
	f.p = authz.Principal{Channel: "mcp", AccountID: 1, ClientID: "synthetic-desktop", TokenID: 1, Scopes: scopes}
	f.deps.authorize = func(ctx context.Context, p authz.Principal, a authz.Action) error {
		return authz.Authorize(ctx, f.store.DB, p, a)
	}
	ctx := context.Background()
	identity := agent.Identity{Principal: f.p, TokenID: 1, ClientID: f.p.ClientID}
	call, err := agent.NewStore(f.store.DB).ReserveCall(ctx, identity, string(discoveryStartAction), strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	a := actor("discovery-mcp-live-token")
	a.Source, a.Label, a.Owner = "mcp_rows", "mcp:synthetic-desktop:1", false
	a.AfterTx = func(ctx context.Context, tx gdb.TX, result any) error {
		return agent.FinishTx(ctx, tx, call, "discovery:"+result.(DiscoveryRun).ID)
	}
	run, err := f.store.discover(ctx, f.input(), f.p, a, f.deps)
	if err != nil || run.Status != "queued" {
		t.Fatal(err)
	}
	row, err := f.store.DB.GetOne(ctx, `SELECT status,result_ref FROM okwhip_agent_calls WHERE id=?`, call.ID)
	if err != nil || row["status"].String() != "success" || row["result_ref"].String() != "discovery:"+run.ID {
		t.Fatal("queue reservation and real MCP audit did not commit together")
	}
	// Keep the caller's stale scopes intact and revoke only in the database.
	exec(t, f.store.DB, `UPDATE okwhip_agent_tokens SET scopes='[]'::JSONB WHERE id=1`)
	f.runtime(t)
	finished := f.wait(t, run.ID, "failed")
	if finished.ErrorCode != "FORBIDDEN" || f.calls.Load() != 0 || finished.RequestsUsed != 0 {
		t.Fatal("stored stale principal bypassed live database scopes")
	}
	if _, err := f.store.getDiscoveryAuthorized(ctx, run.ID, f.p, f.deps); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("stale caller scopes read old discovery")
	}
	a.IdempotencyKey = "discovery-old-token-new-intent"
	if _, err := f.store.discover(ctx, f.input(), f.p, a, f.deps); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("revoked token reserved a new operation")
	}
}
