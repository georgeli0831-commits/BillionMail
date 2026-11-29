package agent

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"testing"
)

func TestExistingTokenDoesNotGainSourcingScopesWhenFeatureEnabled(t *testing.T) {
	f := newAgentFixture(t)
	issued := f.issue(t, "existing-five-scopes")
	if len(issued.Scopes) != 5 {
		t.Fatal("fixture must model a pre-U3 token")
	}
	identity := f.identity(t, issued)
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	for _, action := range authz.SourcingAgentActions() {
		if authz.Authorize(context.Background(), f.db, identity.Principal, action) == nil {
			t.Fatal("old token gained a new scope", action)
		}
	}
	if authz.Authorize(context.Background(), f.db, identity.Principal, authz.SuppressionCheck) != nil {
		t.Fatal("existing granted scope stopped working")
	}
}
