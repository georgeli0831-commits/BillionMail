package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
)

func TestUMConfigAndOwnerActionsNeverUseLegacyBypass(t *testing.T) {
	ctx := context.Background()
	for _, off := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", off)
		if Enabled() || ValidateConfig() != nil {
			t.Fatal("literal false")
		}
		if _, err := NewStore(nil).Issue(ctx, authz.Principal{Channel: "ui"}, IssueInput{}); !errors.Is(err, ErrDisabled) {
			t.Fatal(err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	if ValidateConfig() == nil {
		t.Fatal("missing prerequisite")
	}
	p := authz.Principal{Channel: "ui"}
	if authz.Authorize(ctx, nil, p, authz.TaskOverview) != nil {
		t.Fatal("legacy UI read changed")
	}
	for _, action := range []authz.Action{authz.AgentTokenIssue, authz.AgentTokenList, authz.AgentTokenRevoke, "unknown"} {
		if authz.Authorize(ctx, nil, p, action) == nil {
			t.Fatal("owner action bypass", action)
		}
	}
	if Code(ErrRateLimited) != "RATE_LIMITED" || HTTPStatus(ErrRateLimited) != 429 || strings.Contains(ErrUnavailable.Error(), "SQL") {
		t.Fatal("safe error contract")
	}
}

func TestUMTokenOwnerHashOnlyIdempotencyAndLiveRevocation(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	issued := f.issue(t, "codex-desktop")
	if !issued.Created || !rawPattern.MatchString(issued.Token) || issued.ExpiresAt-issued.CreatedAt != 30*86400 {
		t.Fatal("issued contract")
	}
	row, err := f.db.GetOne(ctx, `SELECT verifier FROM okwhip_agent_tokens WHERE id=?`, issued.ID)
	if err != nil || row["verifier"].String() != digest([]byte(issued.Token)) {
		t.Fatal("hash verifier")
	}
	list, err := f.store.List(ctx, f.owner)
	if err != nil || len(list) != 1 {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(list)
	if strings.Contains(string(encoded), issued.Token) || strings.Contains(string(encoded), "verifier") {
		t.Fatal("secret in metadata")
	}
	input := IssueInput{ClientID: "codex-desktop", Scopes: issued.Scopes, Confirm: true, IdempotencyKey: "fixture-issue-codex-desktop"}
	replay, err := f.store.Issue(ctx, f.owner, input)
	if err != nil || replay.ID != issued.ID || replay.Created || replay.Token != "" {
		t.Fatal("secret replay", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM account`) != 3 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_owner_audit`) != 1 {
		t.Fatal("duplicate identity")
	}
	input.ClientID = "claude-desktop"
	if _, err = f.store.Issue(ctx, f.owner, input); !errors.Is(err, ErrConflict) {
		t.Fatal("same key different input", err)
	}
	input.ClientID = "codex-desktop"
	input.IdempotencyKey = "another-issue-intent"
	if _, err = f.store.Issue(ctx, f.owner, input); !errors.Is(err, ErrConflict) {
		t.Fatal("same active client", err)
	}
	identity := f.identity(t, issued)
	for _, p := range []authz.Principal{f.readonly, identity.Principal} {
		if _, err = f.store.Issue(ctx, p, input); !errors.Is(err, ErrForbidden) {
			t.Fatal("non-owner issued", err)
		}
	}
	for _, action := range authz.AvailableAgentActions() {
		if err := authz.Authorize(ctx, f.db, identity.Principal, action); err != nil {
			t.Fatal(action, err)
		}
	}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, issued.AccountID)
	for _, action := range []authz.Action{authz.SuppressionRemove, authz.SuppressionImport, authz.SuppressionList, authz.AgentTokenIssue, authz.AgentTokenRevoke, "unknown"} {
		if authz.Authorize(ctx, f.db, identity.Principal, action) == nil {
			t.Fatal("mixed role expanded agent", action)
		}
	}
	revoke := RevokeInput{ID: issued.ID, Confirm: false, IdempotencyKey: "fixture-revoke-codex"}
	if _, err = f.store.Revoke(ctx, f.owner, revoke); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing confirm")
	}
	revoke.Confirm = true
	result, err := f.store.Revoke(ctx, f.owner, revoke)
	if err != nil || !result.Revoked {
		t.Fatal(err)
	}
	if again, err := f.store.Revoke(ctx, f.owner, revoke); err != nil || again != result {
		t.Fatal("revoke retry", err)
	}
	if _, err = f.store.Authenticate(ctx, issued.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked authentication", err)
	}
	if authz.Authorize(ctx, f.db, identity.Principal, authz.SuppressionCheck) == nil {
		t.Fatal("old principal survived revoke")
	}
	input.IdempotencyKey = "new-owner-issue-intent"
	replacement, err := f.store.Issue(ctx, f.owner, input)
	if err != nil || replacement.AccountID == issued.AccountID || replacement.Token == issued.Token {
		t.Fatal("explicit replacement", err)
	}
}

func TestUMTokenScopeAccountRoleAndExpiryAreLive(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	issued := f.issue(t, "claude-desktop")
	identity := f.identity(t, issued)
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='["suppression_check"]' WHERE id=?`, issued.ID)
	if authz.Authorize(ctx, f.db, identity.Principal, authz.SuppressionAdd) == nil || authz.Authorize(ctx, f.db, identity.Principal, authz.SuppressionCheck) != nil {
		t.Fatal("scope update not live")
	}
	f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, issued.AccountID)
	if _, err := f.store.Authenticate(ctx, issued.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("inactive account", err)
	}
	f.exec(t, `UPDATE account SET status=1 WHERE account_id=?`, issued.AccountID)
	f.exec(t, `UPDATE role SET status=0 WHERE role_name='agent'`)
	if _, err := f.store.Authenticate(ctx, issued.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("inactive role", err)
	}
	f.exec(t, `UPDATE role SET status=1 WHERE role_name='agent'`)
	f.exec(t, `UPDATE okwhip_agent_tokens SET expires_at=? WHERE id=?`, time.Now().Unix()-1, issued.ID)
	if _, err := f.store.Authenticate(ctx, issued.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("expired token", err)
	}
	for _, bad := range []string{"", "synthetic-admin-api-token", "Bearer " + issued.Token, issued.Token + "\n"} {
		if _, err := f.store.Authenticate(ctx, bad); !errors.Is(err, ErrUnauthorized) {
			t.Fatal("invalid bearer", err)
		}
	}
}

func TestUMTokenOwnerAuditFailureRollsBackIssueAndRevoke(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	f.exec(t, `ALTER TABLE okwhip_agent_owner_audit RENAME TO owner_audit_offline`)
	input := IssueInput{ClientID: "codex-desktop", Scopes: []string{"suppression_check"}, Confirm: true, IdempotencyKey: "fixture-owner-fault"}
	result, err := f.store.Issue(ctx, f.owner, input)
	if !errors.Is(err, ErrUnavailable) || result.Token != "" || result.ID != 0 || f.count(t, `SELECT COUNT(*) FROM account`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`) != 0 {
		t.Fatal("partial issue", err)
	}
	f.exec(t, `ALTER TABLE owner_audit_offline RENAME TO okwhip_agent_owner_audit`)
	issued, err := f.store.Issue(ctx, f.owner, input)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `ALTER TABLE okwhip_agent_owner_audit RENAME TO owner_audit_offline`)
	if result, err := f.store.Revoke(ctx, f.owner, RevokeInput{ID: issued.ID, Confirm: true, IdempotencyKey: "fixture-revoke-fault"}); !errors.Is(err, ErrUnavailable) || result.ID != 0 {
		t.Fatal("partial revoke", err)
	}
	f.identity(t, issued)
}
