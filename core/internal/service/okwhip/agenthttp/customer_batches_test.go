package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"testing"
)

func TestCustomerBatchScopesAreExplicitAndReadOnly(t *testing.T) {
	f := sourcingFixture(t)
	args := customerbatch.ListInput{Limit: 50}
	status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingBatchesList), args), nil)
	if status != 403 {
		t.Fatal("legacy token gained batch scope", status)
	}
	issued, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "engineering-batches", Scopes: []string{string(authz.SourcingBatchesList), string(authz.SourcingBatchCompanies)}, Confirm: true, IdempotencyKey: "explicit-batch-scopes"})
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", CatalogPath, issued.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 2 {
		t.Fatal("new token exposes unrelated tools", status)
	}
	status, body = f.request(t, "POST", CallPath, issued.Token, call(string(authz.SourcingBatchesList), args), nil)
	if status != 200 || body["result"] == nil {
		t.Fatal("batch metadata scope failed", status)
	}
	status, _ = f.request(t, "POST", CallPath, issued.Token, call(string(authz.SourcingCustomsDefault), map[string]any{"confirm": true, "idempotency_key": "no-agent-default"}), nil)
	if status != 403 {
		t.Fatal("batch reader created strategy", status)
	}
}
