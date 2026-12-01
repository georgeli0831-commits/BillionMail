package authz

import (
	"context"
	"errors"
	"testing"
)

func TestTaxonomyNeverEntersAgentProfiles(t *testing.T) {
	for _, action := range []Action{SourcingLabelsList, SourcingLabelsSave, SourcingLabelsArchive} {
		if IsAgentAction(action) {
			t.Fatal("UI vocabulary action entered MCP catalog", action)
		}
		if !errors.Is(Authorize(context.Background(), nil, Principal{Channel: "mcp", AccountID: 1}, action), ErrActionDenied) {
			t.Fatal("MCP vocabulary permission")
		}
	}
}
