package agenthttp

import (
	"context"
	"encoding/json"
	"strings"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingconsole"

	"github.com/gogf/gf/v2/database/gdb"
)

// Okwhip modification, 2026-12-01: hard limits for the controlled import and
// classification MCP profile (codex-import / claude-import). Fixed in code;
// they narrow the native tools, which keep their own strict arguments,
// idempotency, mcp_rows source, 1000-row ceiling, duplicate suggestions and
// the 60-per-minute client limit.
const (
	ImportMaxCalls       = 300 // all calls, per token
	ImportMaxPreviews    = 20  // import previews, per token
	ImportMaxCommits     = 4   // import commits, per token
	ImportMaxRows        = 500 // rows per preview or commit (so at most 2000 committed per token)
	ImportMaxEvidence    = 200 // classification evidence rows added, per token
	ImportMaxValueLength = 500 // characters in one classification value
)

var importToolCaps = map[authz.Action]int{
	authz.SourcingImportPreview: ImportMaxPreviews,
	authz.SourcingImportCommit:  ImportMaxCommits,
	authz.SourcingEvidenceAdd:   ImportMaxEvidence,
}

// ClassificationFields are the only evidence fields this profile may add:
// business classification, never contact, name, domain or status data.
var ClassificationFields = map[string]bool{
	"company_type": true, "company_type_label": true, "business_type": true, "industry": true,
	"category": true, "products": true, "product": true, "hs_codes": true,
}

func importGuard(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) error {
	if !authz.IsImportClient(p.ClientID) {
		return nil
	}
	if !authz.IsImportMCPAction(action) || call.TokenID != p.TokenID {
		return agent.ErrForbidden
	}
	if err := validImportArgs(action, raw); err != nil {
		return err
	}
	return tokenCallCaps(ctx, db, p, action, ImportMaxCalls, importToolCaps)
}

func validImportArgs(action authz.Action, raw json.RawMessage) error {
	switch action {
	case authz.SourcingImportPreview:
		var a sourcingconsole.ImportPreviewArgs
		if json.Unmarshal(raw, &a) != nil || len(a.Import.Rows) < 1 || len(a.Import.Rows) > ImportMaxRows {
			return agent.ErrInvalid
		}
	case authz.SourcingImportCommit:
		var a sourcingconsole.ImportArgs
		if json.Unmarshal(raw, &a) != nil || len(a.Import.Rows) < 1 || len(a.Import.Rows) > ImportMaxRows || strings.TrimSpace(a.IdempotencyKey) == "" {
			return agent.ErrInvalid
		}
	case authz.SourcingEvidenceAdd:
		var a sourcingconsole.EvidenceArgs
		if json.Unmarshal(raw, &a) != nil || !ClassificationFields[a.Evidence.Field] || strings.TrimSpace(a.Evidence.Value) == "" ||
			len([]rune(a.Evidence.Value)) > ImportMaxValueLength || strings.TrimSpace(a.IdempotencyKey) == "" {
			return agent.ErrInvalid
		}
	}
	return nil
}
