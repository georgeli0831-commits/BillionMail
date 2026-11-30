package agent

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

func TestMCPSearchClientScopeIssuanceIsBidirectionallyClosed(t *testing.T) {
	for _, client := range []string{"codex-search", "claude-search"} {
		for _, action := range authz.AgentActions() {
			input := IssueInput{ClientID: client, Scopes: []string{string(action)}, Confirm: true, IdempotencyKey: "synthetic-issue-scope"}
			_, err := normalizeIssue(input)
			if (err == nil) != authz.IsLocalSearchAction(action) {
				t.Fatal("search preset accepted legacy scope", client, action)
			}
		}
	}
	for _, client := range []string{"codex-desktop", "claude-desktop", "arbitrary-client"} {
		for _, action := range authz.LocalSearchAgentActions() {
			if _, err := normalizeIssue(IssueInput{ClientID: client, Scopes: []string{string(action)}, Confirm: true, IdempotencyKey: "synthetic-issue-scope"}); err == nil {
				t.Fatal("legacy or arbitrary client gained new capability", client)
			}
		}
	}
}
