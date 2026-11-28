package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
)

func TestUMIssueRejectsInvalidScopeAndUnconfirmedOwnerIntent(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	base := IssueInput{ClientID: "codex-desktop", Scopes: []string{"suppression_check"}, Confirm: true, IdempotencyKey: "fixture-owner-intent"}
	changes := []func(*IssueInput){
		func(in *IssueInput) { in.ClientID = "CODEx" }, func(in *IssueInput) { in.ClientID = strings.Repeat("a", 33) }, func(in *IssueInput) { in.ClientID = "agent:public" },
		func(in *IssueInput) { in.Scopes = []string{"suppression_remove"} }, func(in *IssueInput) { in.Scopes = nil }, func(in *IssueInput) { in.Scopes = []string{"suppression_check", "suppression_check"} },
		func(in *IssueInput) { in.Confirm = false }, func(in *IssueInput) { in.IdempotencyKey = "short" }, func(in *IssueInput) { in.ValidDays = 91 }, func(in *IssueInput) { in.ValidDays = -1 },
	}
	for index, change := range changes {
		input := base
		change(&input)
		if result, err := f.store.Issue(ctx, f.owner, input); !errors.Is(err, ErrInvalid) || result.ID != 0 || result.Token != "" {
			t.Fatal("invalid input accepted", index, err)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM account`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_owner_audit`) != 0 {
		t.Fatal("invalid intent wrote identity")
	}
	for _, key := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(key, "false")
		if _, err := f.store.Issue(ctx, f.owner, base); !errors.Is(err, ErrUnavailable) {
			t.Fatal("service trusted startup config", key, err)
		}
		for _, action := range []authz.Action{authz.AgentTokenIssue, authz.AgentTokenList, authz.AgentTokenRevoke} {
			if authz.Authorize(ctx, f.db, f.owner, action) == nil {
				t.Fatal("owner action bypass", key, action)
			}
		}
		t.Setenv(key, "true")
	}
}

func TestUMUIReadonlyMatrixAndActiveOwnerAreEnforced(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	for _, action := range []authz.Action{authz.TaskOverview, authz.APIOverviewStats, authz.TaskSendCountSummary} {
		if authz.Authorize(ctx, f.db, f.readonly, action) != nil {
			t.Fatal("readonly aggregate changed", action)
		}
	}
	for _, action := range []authz.Action{authz.SuppressionAdd, authz.SuppressionCheck, authz.SuppressionRemove, authz.AgentTokenIssue, authz.AgentTokenRevoke, "unknown"} {
		if authz.Authorize(ctx, f.db, f.readonly, action) == nil {
			t.Fatal("readonly expanded", action)
		}
	}
	f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, f.owner.AccountID)
	if _, err := f.store.List(ctx, f.owner); !errors.Is(err, ErrForbidden) {
		t.Fatal("inactive owner listed", err)
	}
	f.exec(t, `UPDATE account SET status=1 WHERE account_id=?`, f.owner.AccountID)
	f.exec(t, `UPDATE role SET status=0 WHERE role_name='admin'`)
	if _, err := f.store.List(ctx, f.owner); !errors.Is(err, ErrForbidden) {
		t.Fatal("inactive owner role listed", err)
	}
}
