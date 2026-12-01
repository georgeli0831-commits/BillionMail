package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestMCPLocalPreviewInvalidAndMissingBudgetNeverCallsProvider(t *testing.T) {
	f, _, identity := localSearchFixture(t)
	ctx := context.Background()
	networkCalls := 0
	config := func(...string) (sourcingsearch.LocalSearchState, error) {
		return sourcingsearch.LocalSearchState{Enabled: true, HasAPIKey: true}, nil
	}
	preview := func(context.Context, sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error) {
		networkCalls++
		return sourcingsearch.LocalSearchPreview{}, nil
	}
	for _, raw := range []string{
		`{"provider":"brave","count":21,"query":"synthetic","confirm":true,"request_id":"synthetic-invalid"}`,
		`{"provider":"serper","count":11,"query":"synthetic","confirm":true,"request_id":"synthetic-invalid"}`,
		`{"provider":"brave","count":1,"query":"synthetic","confirm":false,"request_id":"synthetic-invalid"}`,
		`{"provider":"hunter","count":1,"query":"synthetic","confirm":true,"request_id":"synthetic-invalid"}`,
		`{"provider":"unknown","count":1,"query":"synthetic","confirm":true,"request_id":"synthetic-invalid"}`,
		`{"provider":"brave","count":1,"query":"synthetic","confirm":true,"request_id":"short"}`,
		`{"provider":"brave","count":1,"query":"synthetic","confirm":true,"request_id":"synthetic-invalid","api_key":"synthetic"}`,
		`{"provider":"brave","provider":"exa"}`, `{"provider":null}`, `{"Provider":"brave"}`,
	} {
		call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, json.RawMessage(raw), config, preview); !errors.Is(err, agent.ErrInvalid) {
			t.Fatal("invalid exact MCP arguments accepted", err)
		}
	}
	t.Setenv(agent.SearchDailyLimitEnv, "")
	call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash("synthetic-valid"))
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"provider":"brave","count":1,"query":"synthetic","confirm":true,"request_id":"synthetic-valid"}`)
	if _, err = localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, raw, config, preview); !errors.Is(err, agent.ErrUnavailable) {
		t.Fatal("missing budget did not refuse", err)
	}
	if networkCalls != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 0 {
		t.Fatal("invalid or unbudgeted arguments performed paid work")
	}
}

func TestMCPLocalPreviewCancellationAndRevocationDiscardResultsWithoutRefund(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			f, token, identity := localSearchFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash("synthetic-"+mode))
			if err != nil {
				t.Fatal(err)
			}
			config := func(...string) (sourcingsearch.LocalSearchState, error) {
				return sourcingsearch.LocalSearchState{Enabled: true, HasAPIKey: true}, nil
			}
			requests := 0
			preview := func(ctx context.Context, _ sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error) {
				requests++
				switch mode {
				case "cancel":
					cancel()
				case "deadline":
					<-ctx.Done()
				case "revoke":
					f.exec(t, `UPDATE okwhip_agent_tokens SET revoked_at=1 WHERE id=?`, token.ID)
				}
				return sourcingsearch.LocalSearchPreview{Provider: "brave", Ephemeral: true, RequestsUsed: 1}, nil
			}
			started := time.Now()
			raw := json.RawMessage(`{"provider":"brave","query":"synthetic","count":1,"confirm":true,"request_id":"synthetic-cancelled"}`)
			result, err := localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, raw, config, preview)
			if err == nil || result != nil || requests != 1 || time.Since(started) > time.Second {
				t.Fatal("cancelled/revoked result was returned, retried or ignored deadline", err, requests)
			}
			row, err := f.db.GetOne(context.Background(), `SELECT request_count FROM okwhip_agent_search_daily`)
			if err != nil || row["request_count"].Int() != 1 {
				t.Fatal("uncertain provider attempt was incorrectly refunded", err)
			}
		})
	}
}
