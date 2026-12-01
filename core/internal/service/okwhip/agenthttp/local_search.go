package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gogf/gf/v2/database/gdb"
)

const localSearchTimeout = 6 * time.Second

type localSearchStatusArgs struct {
	Provider string `json:"provider"`
}

type localSearchPreviewArgs struct {
	Provider       string `json:"provider"`
	Query          string `json:"query"`
	Domain         string `json:"domain"`
	Count          int    `json:"count"`
	Country        string `json:"country"`
	SearchLang     string `json:"search_lang"`
	ContactChannel string `json:"contact_channel"`
	RequestID      string `json:"request_id"`
	Confirm        bool   `json:"confirm"`
}

func (a localSearchPreviewArgs) query() sourcingsearch.LocalProviderQuery {
	return sourcingsearch.LocalProviderQuery{Provider: a.Provider, Query: a.Query, Domain: a.Domain, Count: a.Count, Country: a.Country, SearchLang: a.SearchLang, ContactChannel: a.ContactChannel}
}

func executeLocalSearch(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) (any, error) {
	return localSearchWith(ctx, db, p, call, action, raw, sourcingsearch.GetLocalSearchConfig, sourcingsearch.PreviewLocalProvider)
}

// Dependencies are passed explicitly for offline tests; runtime uses the same
// production configuration and single-request preview services as the UI.
func localSearchWith(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage, config func(...string) (sourcingsearch.LocalSearchState, error), preview func(context.Context, sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error)) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, localSearchTimeout)
	defer cancel()
	if !authz.IsLocalSearchAction(action) || authz.Authorize(ctx, db, p, action) != nil {
		return nil, agent.ErrForbidden
	}
	store := agent.NewStore(db)
	if action == authz.SourcingSearchConfigStatus {
		var args localSearchStatusArgs
		if strict(raw, &args) != nil || (args.Provider != "" && !localSearchProvider(args.Provider)) {
			return nil, agent.ErrInvalid
		}
		providers := []string{"brave", "serper", "tavily", "exa", "hunter"}
		if args.Provider != "" {
			providers = []string{args.Provider}
		}
		states := []sourcingsearch.LocalSearchState{}
		for _, provider := range providers {
			state, err := config(provider)
			if err != nil {
				return nil, agent.ErrUnavailable
			}
			states = append(states, state)
		}
		budget, err := store.SearchBudget(ctx, p)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil || authz.Authorize(ctx, db, p, action) != nil {
			return nil, agent.ErrForbidden
		}
		return map[string]any{"providers": states, "local_budget": budget, "provider_account_balance": "unknown", "provider_network_requests": 0}, nil
	}
	var args localSearchPreviewArgs
	if strict(raw, &args) != nil || !args.Confirm || !localSearchProvider(args.Provider) || args.Count < 1 || args.Count > localSearchCountLimit(args.Provider) || !utf8.ValidString(args.Query) || utf8.RuneCountInString(args.Query) > customerbatch.MaxQueryRunes || len(args.Domain) > 253 || len(args.Country) > 2 || len(args.SearchLang) > 16 || strings.ContainsAny(args.Query+args.Domain, "\x00\r\n") || (args.ContactChannel != "" && args.ContactChannel != "any" && args.ContactChannel != "email" && args.ContactChannel != "whatsapp") {
		return nil, agent.ErrInvalid
	}
	if (args.Provider == "hunter" && strings.TrimSpace(args.Domain) == "") || (args.Provider != "hunter" && strings.TrimSpace(args.Query) == "") {
		return nil, agent.ErrInvalid
	}
	state, err := config(args.Provider)
	if err != nil || !state.Enabled || !state.HasAPIKey {
		return nil, agent.ErrUnavailable
	}
	if err = store.ReserveSearchAttempt(ctx, p, call, args.RequestID, args.Provider, hash(args), customerbatch.Parameters{Query: args.Query, Domain: args.Domain, Country: args.Country, SearchLang: args.SearchLang, TargetChannel: args.ContactChannel}); err != nil {
		return nil, err
	}
	// Re-check live token/role immediately before paid I/O and after it. A failed
	// check or cancellation never causes retry or refund of an uncertain attempt.
	if authz.Authorize(ctx, db, p, action) != nil {
		return nil, agent.ErrForbidden
	}
	result, err := preview(ctx, args.query())
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer finishCancel()
	authorized := authz.Authorize(ctx, db, p, action) == nil
	validResult := err == nil && ctx.Err() == nil && result.Ephemeral && result.Provider == args.Provider && len(result.Results) <= args.Count && result.RequestsUsed >= 0 && result.RequestsUsed <= 1
	status := "completed"
	counts := customerbatch.Counts{Results: len(result.Results)}
	if !validResult || !authorized {
		status = "failed"
		counts = customerbatch.Counts{Failed: 1}
	}
	if finishErr := db.Transaction(finishCtx, func(ctx context.Context, tx gdb.TX) error {
		return customerbatch.UpdateTx(tx, "mcp_preview", digestRequestID(p.ClientID+"\x00"+args.RequestID), status, counts)
	}); finishErr != nil {
		return nil, agent.ErrUnavailable
	}
	if !validResult {
		return nil, agent.ErrUnavailable
	}
	if !authorized {
		return nil, agent.ErrForbidden
	}
	budget, err := store.SearchBudget(ctx, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"preview": result, "local_budget": budget, "may_charge": true, "automatic_retry": false, "billing_after_cancel": "unknown"}, nil
}

func localSearchCountLimit(provider string) int {
	if provider == "brave" {
		return 20
	}
	return 10
}

func localSearchProvider(provider string) bool {
	return provider == "brave" || provider == "serper" || provider == "tavily" || provider == "exa" || provider == "hunter"
}

func digestRequestID(value string) string {
	v := sha256.Sum256([]byte(value))
	return hex.EncodeToString(v[:])
}
