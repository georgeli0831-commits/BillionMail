package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPPreviewUses600RuneQueryContract(t *testing.T) {
	f, _, identity := localSearchFixture(t)
	ctx := context.Background()
	query := strings.Repeat("供", 600)
	tools := localSearchTools()
	properties := tools[1].InputSchema["properties"].(map[string]any)
	if properties["query"].(map[string]any)["maxLength"] != customerbatch.MaxQueryRunes {
		t.Fatal("MCP schema query bound diverged")
	}
	args := localSearchPreviewArgs{Provider: "brave", Query: query, Count: 1, Confirm: true, RequestID: "query-600-runes"}
	raw, _ := json.Marshal(args)
	call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash(args))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	config := func(p ...string) (sourcingsearch.LocalSearchState, error) {
		return sourcingsearch.LocalSearchState{Provider: p[0], Enabled: true, HasAPIKey: true}, nil
	}
	preview := func(_ context.Context, in sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error) {
		calls++
		if in.Query != query {
			t.Fatal("MCP query truncated")
		}
		return sourcingsearch.LocalSearchPreview{Provider: "brave", Ephemeral: true, RequestsUsed: 1}, nil
	}
	if _, err := localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, raw, config, preview); err != nil || calls != 1 {
		t.Fatal("MCP 600-rune query rejected", err, calls)
	}
}
