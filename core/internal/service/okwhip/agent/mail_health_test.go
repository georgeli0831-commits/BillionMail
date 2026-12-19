package agent

import (
	"slices"
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
)

func TestMailHealthIssuanceRequiresEnabledScope(t *testing.T) {
	const scope = string(authz.MailHealthSummary)
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_MCP_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv(RemoteModeEnv, RemoteMode)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	for _, client := range RemoteClients() {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
		issue := IssueInput{ClientID: client, Scopes: []string{scope}, ValidDays: 7, Confirm: true, IdempotencyKey: "synthetic-health-issue"}
		if _, err := normalizeIssue(issue); err == nil || slices.Contains(RemoteAvailableActions(), authz.MailHealthSummary) {
			t.Fatal("disabled scope offered or granted")
		}
		t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
		if _, err := normalizeIssue(issue); err != nil || !slices.Contains(RemoteAvailableActions(), authz.MailHealthSummary) {
			t.Fatal("explicit read grant refused", err)
		}
		issue.Scopes = []string{string(authz.TaskOverview)}
		issued, err := normalizeIssue(issue)
		if err != nil || !slices.Equal(issued.Scopes, issue.Scopes) {
			t.Fatal("existing token request gained a scope")
		}
		issue.Scopes = []string{scope, string(authz.SourcingBatchMailCampaignQueue)}
		if _, err := normalizeIssue(issue); err == nil {
			t.Fatal("read scope allowed queue operation")
		}
	}
}
