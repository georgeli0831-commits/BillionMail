package agenthttp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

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

// importLiveTx re-checks an import token inside the business transaction,
// after any native lock wait: the token is still live and still holds the
// action, and its single issuer is still an active administrator. The token,
// issue record and issuer account/role rows stay share-locked until commit,
// so a revocation or demotion committed first is seen and rolls the write
// back, and one started later waits for this transaction to end.
func importLiveTx(tx gdb.TX, p authz.Principal, action authz.Action) error {
	if !authz.IsImportClient(p.ClientID) || p.TokenID <= 0 || p.AccountID <= 0 {
		return authz.ErrActionDenied
	}
	issuers, err := tx.GetAll(`SELECT o.actor_id FROM okwhip_agent_tokens t JOIN okwhip_agent_owner_audit o ON o.token_id=t.id AND o.action='issue'
 WHERE t.id=? AND t.account_id=? AND t.client_id=? AND t.revoked_at=0 AND t.expires_at>? AND t.scopes @> jsonb_build_array(CAST(? AS TEXT)) FOR SHARE OF t, o`,
		p.TokenID, p.AccountID, p.ClientID, time.Now().Unix(), string(action))
	if err != nil {
		return err
	}
	if len(issuers) != 1 || issuers[0]["actor_id"].Int64() <= 0 {
		return authz.ErrActionDenied
	}
	live, err := tx.GetValue(`SELECT count(*) FROM (SELECT 1 FROM account a JOIN account_role ar ON ar.account_id=a.account_id JOIN role r ON r.role_id=ar.role_id
 WHERE a.account_id=? AND a.status=1 AND r.status=1 AND r.role_name='admin' FOR SHARE OF a, ar, r) live`, issuers[0]["actor_id"].Int64())
	if err != nil {
		return err
	}
	if live.Int() == 0 {
		return authz.ErrActionDenied
	}
	return authz.LockActiveAgentTx(tx, p.AccountID)
}
