package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestMCPLocalBraveTwentyProviderBoundaries(t *testing.T) {
	f := newHTTPFixturePrefix(t, "mcpdraft")
	for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv(agent.SearchDailyLimitEnv, "5")
	ctx := context.Background()
	token, err := agent.NewStore(f.db).Issue(ctx, f.owner, agent.IssueInput{ClientID: "codex-search", Scopes: []string{string(authz.SourcingSearchPreview)}, Confirm: true, IdempotencyKey: "synthetic-mcp-twenty"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := agent.NewStore(f.db).Authenticate(ctx, token.Token)
	if err != nil {
		t.Fatal(err)
	}
	config := func(...string) (sourcingsearch.LocalSearchState, error) {
		return sourcingsearch.LocalSearchState{Enabled: true, HasAPIKey: true}, nil
	}
	requests := 0
	preview := func(_ context.Context, query sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error) {
		requests++
		if query.Provider != "brave" || query.Count != 20 {
			t.Fatal("unexpected provider request", query.Provider, query.Count)
		}
		return sourcingsearch.LocalSearchPreview{Provider: query.Provider, Ephemeral: true, RequestsUsed: 1, Results: make([]sourcingsearch.LocalSearchResult, 20)}, nil
	}
	for index, input := range []localSearchPreviewArgs{
		{Provider: "brave", Count: 20}, {Provider: "brave", Count: 21}, {Provider: "serper", Count: 11},
	} {
		input.Query, input.Confirm, input.RequestID = "synthetic culinary distributor", true, fmt.Sprintf("twenty-request-%d", index)
		raw, _ := json.Marshal(input)
		call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash(input))
		if err != nil {
			t.Fatal(err)
		}
		_, err = localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, raw, config, preview)
		if index == 0 && err != nil {
			t.Fatal("Brave20 refused", err)
		}
		if index > 0 && !errors.Is(err, agent.ErrInvalid) {
			t.Fatal("provider limit widened", err)
		}
	}
	if requests != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 1 {
		t.Fatal("invalid count started provider work")
	}
}
