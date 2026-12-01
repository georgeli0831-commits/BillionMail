package agenthttp

import (
	"context"
	"encoding/json"
	"strings"

	"billionmail-core/internal/service/okwhip/acquisitionconsole"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"

	"github.com/gogf/gf/v2/database/gdb"
)

// Okwhip modification, 2026-12-01: hard limits for the controlled
// acquisition MCP profile (codex-acquire / claude-acquire). They are fixed
// in code; a token cannot raise them. They narrow the native tools, which
// keep their own validation, idempotency, daily search budget and AI run
// budget. Every call is counted against the token after the call row is
// reserved, so concurrent calls can only refuse, never overrun.
const (
	AcquisitionMaxCalls        = 300                         // all calls, per token
	AcquisitionMaxPreviews     = 20                          // Brave previews, per token
	AcquisitionMaxSearchRuns   = 20                          // local pool searches, per token
	AcquisitionMaxAIRuns       = 5                           // AI screening/research runs, per token
	AcquisitionMaxWhatsAppRuns = 20                          // WhatsApp acquisition snapshots, per token
	AcquisitionPreviewCount    = 10                          // results per Brave preview
	AcquisitionRunLimit        = 100                         // rows per search / WhatsApp snapshot
	AcquisitionAICompanies     = 10                          // companies per AI run
	AcquisitionAIURLs          = 10                          // explicit public URLs in total per AI run
	AcquisitionAIPages         = authz.AcquisitionAIMaxPages // pages actually fetched per AI run, defaults included
)

var acquisitionToolCaps = map[authz.Action]int{
	authz.SourcingSearchPreview:    AcquisitionMaxPreviews,
	authz.SourcingSearchStart:      AcquisitionMaxSearchRuns,
	authz.SourcingAIStart:          AcquisitionMaxAIRuns,
	authz.WhatsAppAcquisitionStart: AcquisitionMaxWhatsAppRuns,
}

// acquisitionGuard runs before an acquisition client's call is dispatched.
func acquisitionGuard(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) error {
	if !authz.IsAcquisitionClient(p.ClientID) {
		return nil
	}
	if !authz.IsAcquisitionMCPAction(action) || call.TokenID != p.TokenID {
		return agent.ErrForbidden
	}
	if err := validAcquisitionArgs(action, raw); err != nil {
		return err
	}
	if action == authz.SourcingAIStart {
		var a sourcingconsole.AIStartArgs
		_ = json.Unmarshal(raw, &a)
		pages, err := acquisitionAIPages(ctx, db, a.Input)
		if err != nil {
			return agent.ErrUnavailable
		}
		if pages > AcquisitionAIPages {
			return agent.ErrInvalid
		}
	}
	return tokenCallCaps(ctx, db, p, action, AcquisitionMaxCalls, acquisitionToolCaps)
}

// tokenCallCaps counts the token's reserved calls (this one included), in
// total and for capped tools. Concurrent calls can only refuse, never overrun.
func tokenCallCaps(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, maxCalls int, caps map[authz.Action]int) error {
	total, err := db.GetValue(ctx, `SELECT count(*) FROM okwhip_agent_calls WHERE token_id=? AND client_id=?`, p.TokenID, p.ClientID)
	if err != nil {
		return agent.ErrUnavailable
	}
	if total.Int() > maxCalls {
		return agent.ErrRateLimited
	}
	if limit, ok := caps[action]; ok {
		used, err := db.GetValue(ctx, `SELECT count(*) FROM okwhip_agent_calls WHERE token_id=? AND client_id=? AND tool=?`, p.TokenID, p.ClientID, string(action))
		if err != nil {
			return agent.ErrUnavailable
		}
		if used.Int() > limit {
			return agent.ErrRateLimited
		}
	}
	return nil
}

// hasKeyword: an explicit positive keyword filter (include all or any).
func hasKeyword(f sourcing.Filters) bool {
	for _, k := range append(append([]sourcing.Keyword{}, f.IncludeAll...), f.IncludeAny...) {
		if strings.TrimSpace(k.Term) != "" {
			return true
		}
	}
	return false
}

func validAcquisitionArgs(action authz.Action, raw json.RawMessage) error {
	key := func(k string) bool { return strings.TrimSpace(k) != "" }
	switch action {
	case authz.SourcingSearchPreview:
		var a localSearchPreviewArgs
		if json.Unmarshal(raw, &a) != nil || a.Provider != "brave" || strings.TrimSpace(a.Query) == "" || a.Count < 1 || a.Count > AcquisitionPreviewCount || !key(a.RequestID) {
			return agent.ErrInvalid
		}
	case authz.SourcingSearchStart:
		var a sourcingconsole.SearchStartArgs
		if json.Unmarshal(raw, &a) != nil || !hasKeyword(a.Filters) || a.Limit < 1 || a.Limit > AcquisitionRunLimit || !key(a.IdempotencyKey) {
			return agent.ErrInvalid
		}
	case authz.SourcingAIStart:
		var a sourcingconsole.AIStartArgs
		// URLs are grouped per company (up to 3 each natively): the cap is on
		// the total number of URLs, counted before anything else is checked.
		if json.Unmarshal(raw, &a) != nil {
			return agent.ErrInvalid
		}
		urls := 0
		for _, company := range a.Input.URLs {
			urls += len(company.URLs)
		}
		if urls > AcquisitionAIURLs || len(a.Input.URLs) > AcquisitionAICompanies || !hasKeyword(a.Input.Filters) || len(a.Input.CompanyIDs) > AcquisitionAICompanies || !key(a.IdempotencyKey) {
			return agent.ErrInvalid
		}
	case authz.SourcingAICancel:
		var a sourcingconsole.AICancelArgs
		if json.Unmarshal(raw, &a) != nil || !key(a.IdempotencyKey) {
			return agent.ErrInvalid
		}
	case authz.WhatsAppAcquisitionStart:
		var a acquisitionconsole.StartArgs
		if json.Unmarshal(raw, &a) != nil || !hasKeyword(a.Input.Filters) || a.Limit < 1 || a.Limit > AcquisitionRunLimit || !key(a.IdempotencyKey) {
			return agent.ErrInvalid
		}
	}
	return nil
}

// acquisitionAIPages counts the pages a research run would actually fetch,
// with the native rule: a company's explicit URLs when given, otherwise its
// home, contact and about pages when it has a domain. A company that cannot
// be read counts as three pages. Screening fetches nothing. The UI keeps the
// native strategy limits; only this profile is capped.
func acquisitionAIPages(ctx context.Context, db gdb.DB, in sourcingai.StartInput) (int, error) {
	if in.Mode != "research" {
		return 0, nil
	}
	explicit := map[int64]int{}
	for _, entry := range in.URLs {
		explicit[entry.CompanyID] = len(entry.URLs)
	}
	pages := 0
	for _, id := range in.CompanyIDs {
		if n, ok := explicit[id]; ok {
			pages += n
			continue
		}
		domain, err := db.GetValue(ctx, `SELECT COALESCE(domain,'') FROM okwhip_sourcing_companies WHERE id=?`, id)
		if err != nil {
			return 0, err
		}
		if domain.IsNil() || domain.String() != "" {
			pages += len(sourcingai.DefaultResearchPaths)
		}
	}
	return pages, nil
}
