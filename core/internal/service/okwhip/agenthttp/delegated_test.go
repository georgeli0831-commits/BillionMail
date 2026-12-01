package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Okwhip modification, 2026-12-01: delegated owner read of UI-started AI tasks.
func TestRemoteDelegatedOwnerAIRead(t *testing.T) {
	f := aiHTTPFixture(t, true)
	args := seedAIHTTP(t, f)
	ctx := context.Background()
	store := sourcingai.NewStore(f.db)
	uiActor := func(id int64, key string) sourcing.Actor {
		return sourcing.Actor{ID: id, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: key}
	}
	ownerRun, err := store.Start(ctx, args.Input, f.owner, uiActor(f.owner.AccountID, "ui-owner-run"))
	if err != nil {
		t.Fatal(err)
	}
	row, err := f.db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES ('synthetic-owner-2','!no-login','',1) RETURNING account_id`)
	if err != nil {
		t.Fatal(err)
	}
	other := authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, other.AccountID)
	otherRun, err := store.Start(ctx, args.Input, other, uiActor(other.AccountID, "ui-other-owner-run"))
	if err != nil {
		t.Fatal(err)
	}
	clientRun := f.sourcingCall(t, string(authz.SourcingAIStart), args)["id"].(string)

	// A local (legacy) client issued by the same owner, holding AI read and
	// cancel scopes, keeps strict client isolation: no read, no cancel.
	for _, action := range []authz.Action{authz.SourcingAIGet, authz.SourcingAIResult} {
		if status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(action), sourcingconsole.SearchGetArgs{RunID: ownerRun.ID}), nil); status == 200 || body["result"] != nil {
			t.Fatalf("legacy client read the owner UI task via %s", action)
		}
	}
	if got := f.sourcingCall(t, string(authz.SourcingAIGet), sourcingconsole.SearchGetArgs{RunID: clientRun}); got["id"] != clientRun {
		t.Fatal("legacy client lost its own task")
	}
	cancel := sourcingconsole.AICancelArgs{RunID: ownerRun.ID, Version: ownerRun.Version, IdempotencyKey: "delegated-cancel-1"}
	if status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingAICancel), cancel), nil); status == 200 {
		t.Fatal("cancel used the delegated read branch")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs WHERE id=? AND status='queued' AND cancel_requested=FALSE`, ownerRun.ID) != 1 {
		t.Fatal("UI task changed by a client cancel")
	}

	dir := socketDir(t)
	old := socketPath
	socketPath = filepath.Join(dir, "agent.sock")
	t.Cleanup(func() { socketPath = old })
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	scopes := []string{string(authz.SourcingAIGet), string(authz.SourcingAIResult)}
	claude, err := issueRemote(f, "claude-remote", scopes, 7)
	if err != nil {
		t.Fatal(err)
	}
	codex, err := issueRemote(f, "codex-remote", scopes, 7)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := Start(ctx, f.db)
	if err != nil || runtime.server == nil {
		t.Fatalf("production socket listener did not start: %v", err)
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = runtime.Stop(stop)
	})
	c := socketClient{path: socketPath}
	read := func(token agent.IssuedToken, client string, action authz.Action, id string) (int, map[string]interface{}) {
		return c.do(t, "POST", CallPath, token.Token, map[string]string{RemoteHeader: client}, call(string(action), sourcingconsole.SearchGetArgs{RunID: id}))
	}
	tokens := []struct {
		client string
		token  agent.IssuedToken
	}{{"claude-remote", claude}, {"codex-remote", codex}}
	for _, item := range tokens {
		for _, action := range []authz.Action{authz.SourcingAIGet, authz.SourcingAIResult} {
			status, body := read(item.token, item.client, action, ownerRun.ID)
			result, _ := body["result"].(map[string]interface{})
			if run, ok := result["run"].(map[string]interface{}); ok {
				result = run
			}
			if status != 200 || result["id"] != ownerRun.ID {
				t.Fatalf("%s %s of issuer-owner UI task: %d %v", item.client, action, status, body)
			}
			for name, id := range map[string]string{"other owner": otherRun.ID, "other client": clientRun} {
				if status, body := read(item.token, item.client, action, id); status == 200 || body["result"] != nil {
					t.Fatalf("%s read %s private task via %s", item.client, name, action)
				}
			}
		}
	}

	// The issuer must still be an active admin owner.
	f.exec(t, `DELETE FROM account_role WHERE account_id=?`, f.owner.AccountID)
	if status, _ := read(codex, "codex-remote", authz.SourcingAIGet, ownerRun.ID); status == 200 {
		t.Fatal("delegated read survived the issuer losing owner rights")
	}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.owner.AccountID)
	// The issue audit must name the owner exactly.
	f.exec(t, `UPDATE okwhip_agent_owner_audit SET actor_id=? WHERE action='issue' AND token_id=?`, other.AccountID, codex.ID)
	if status, _ := read(codex, "codex-remote", authz.SourcingAIGet, ownerRun.ID); status == 200 {
		t.Fatal("delegated read without an exact issuer audit")
	}
	f.exec(t, `UPDATE okwhip_agent_owner_audit SET actor_id=? WHERE action='issue' AND token_id=?`, f.owner.AccountID, codex.ID)
	if status, _ := read(codex, "codex-remote", authz.SourcingAIGet, ownerRun.ID); status != 200 {
		t.Fatal("restored issuer audit not accepted")
	}

	// Revocation ends delegated read at once and does not affect the other client.
	if _, err := agent.NewStore(f.db).Revoke(ctx, f.owner, agent.RevokeInput{ID: claude.ID, Confirm: true, IdempotencyKey: "delegated-revoke-claude"}); err != nil {
		t.Fatal(err)
	}
	if status, _ := read(claude, "claude-remote", authz.SourcingAIGet, ownerRun.ID); status != 401 {
		t.Fatal("revoked token kept delegated read")
	}
	if status, _ := read(codex, "codex-remote", authz.SourcingAIResult, ownerRun.ID); status != 200 {
		t.Fatal("revoking one client removed the other client's read")
	}

	// Reads never start work or spend provider budget.
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 3 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs WHERE status<>'queued'`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_page_cache`) != 0 {
		t.Fatal("delegated read changed task state or fetched pages")
	}
}
