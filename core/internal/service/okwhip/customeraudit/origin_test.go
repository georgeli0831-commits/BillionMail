package customeraudit

// Spec D5 store side: MCP runs are bound to their token, narrowed, capped,
// and every write re-checks the token inside its own transaction.

import (
	"context"
	"errors"
	"testing"
)

func TestMCPRunsAreBoundCappedAndRevocableInsideTheTransaction(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	// Production-managed tokens belong to their own agent account, while
	// account 1 remains the issuing administrator.
	exec(t, db, `INSERT INTO account VALUES(3,1)`)
	exec(t, db, `INSERT INTO role VALUES(3,'agent',1)`)
	exec(t, db, `INSERT INTO account_role VALUES(3,3)`)
	exec(t, db, `CREATE TABLE okwhip_agent_tokens(id BIGINT PRIMARY KEY, account_id BIGINT NOT NULL, client_id TEXT NOT NULL, revoked_at BIGINT NOT NULL DEFAULT 0, expires_at BIGINT NOT NULL)`)
	exec(t, db, `INSERT INTO okwhip_agent_tokens VALUES(7,3,'codex-audit',0,4102444800)`)
	origin := Origin{ClientID: "codex-audit", TokenID: 7}
	s.ActorCheck = TokenActorCheck(origin)

	if _, err := s.CreateRunFor(ctx, 1, Scope{Kinds: []string{KindContact}}, "mcp-7-unfiltered-0001", origin); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an MCP run needs a filter: %v", err)
	}
	run, err := s.CreateRunFor(ctx, 1, Scope{Kinds: []string{KindContact}, GroupID: 1}, "mcp-7-group-00000001", origin)
	if err != nil || run.OriginToken != 7 || run.OriginClient != "codex-audit" || run.AIBudget.Calls != MCPAIBudgetCalls || run.AIBudget.Tokens != MCPAIBudgetTokens {
		t.Fatalf("bound run: %+v %v", run, err)
	}
	// The same key from the console is a different request.
	if _, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindContact}, GroupID: 1}, "mcp-7-group-00000001"); !errors.Is(err, ErrIdempotency) {
		t.Fatalf("console replay of an MCP key: %v", err)
	}
	// Revoked between the adapter's check and the write: nothing commits.
	exec(t, db, `UPDATE okwhip_agent_tokens SET revoked_at=1 WHERE id=7`)
	before, _ := db.GetValue(ctx, `SELECT processed FROM okwhip_customer_audit_runs WHERE id=?`, run.ID)
	if _, err := s.Step(ctx, 1, run.ID); !errors.Is(err, ErrActor) {
		t.Fatalf("step after revocation: %v", err)
	}
	if after, _ := db.GetValue(ctx, `SELECT processed FROM okwhip_customer_audit_runs WHERE id=?`, run.ID); after.Int() != before.Int() {
		t.Fatal("a revoked token advanced the run")
	}
	// Too many frozen rows is refused and rolled back.
	exec(t, db, `UPDATE okwhip_agent_tokens SET revoked_at=0 WHERE id=7`)
	exec(t, db, `UPDATE okwhip_customer_audit_runs SET state='cancelled' WHERE id=?`, run.ID)
	exec(t, db, `INSERT INTO bm_contacts(email,group_id) SELECT 'bulk'||g||'@example.invalid',1 FROM generate_series(1,?) g`, MCPMaxRunRows)
	if _, err := s.CreateRunFor(ctx, 1, Scope{Kinds: []string{KindContact}, GroupID: 1, CreatedFrom: 1}, "mcp-7-too-large-0001", origin); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversized run: %v", err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_runs WHERE origin_token=7`); n.Int() != 1 {
		t.Fatal("an oversized run was committed")
	}
}

func TestMCPAuditSubjectDisableAndAgentRemovalRefuseTheWrite(t *testing.T) {
	for _, change := range []string{"disable", "remove_agent"} {
		t.Run(change, func(t *testing.T) {
			s, db := fixture(t)
			seed(t, db)
			ctx := context.Background()
			exec(t, db, `INSERT INTO account VALUES(3,1)`)
			exec(t, db, `INSERT INTO role VALUES(3,'agent',1)`)
			exec(t, db, `INSERT INTO account_role VALUES(3,3)`)
			exec(t, db, `CREATE TABLE okwhip_agent_tokens(id BIGINT PRIMARY KEY, account_id BIGINT NOT NULL, client_id TEXT NOT NULL, revoked_at BIGINT NOT NULL DEFAULT 0, expires_at BIGINT NOT NULL)`)
			exec(t, db, `INSERT INTO okwhip_agent_tokens VALUES(7,3,'codex-audit',0,4102444800)`)
			origin := Origin{ClientID: "codex-audit", TokenID: 7}
			s.ActorCheck = TokenActorCheck(origin)
			run, err := s.CreateRunFor(ctx, 1, Scope{Kinds: []string{KindContact}, GroupID: 1}, "mcp-subject-boundary-0001", origin)
			if err != nil {
				t.Fatal("valid managed subject cannot create run", err)
			}
			before, err := db.GetValue(ctx, `SELECT processed FROM okwhip_customer_audit_runs WHERE id=?`, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if change == "disable" {
				exec(t, db, `UPDATE account SET status=0 WHERE account_id=3`)
			} else {
				exec(t, db, `DELETE FROM account_role WHERE account_id=3 AND role_id=3`)
			}
			if _, err := s.Step(ctx, 1, run.ID); !errors.Is(err, ErrActor) {
				t.Fatal("changed managed subject advanced the audit", err)
			}
			after, err := db.GetValue(ctx, `SELECT processed FROM okwhip_customer_audit_runs WHERE id=?`, run.ID)
			if err != nil || after.Int() != before.Int() {
				t.Fatal("refused subject changed persisted progress", err)
			}
		})
	}
}
