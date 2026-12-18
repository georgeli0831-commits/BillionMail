package authz

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type Action string

const (
	SuppressionCheck     Action = "suppression_check"
	SuppressionAdd       Action = "suppression_add"
	TaskOverview         Action = "get_task_overview"
	APIOverviewStats     Action = "get_api_overview_stats"
	TaskSendCountSummary Action = "get_task_send_count_summary"
	MailHealthSummary    Action = "get_mail_health_summary"
	SuppressionList      Action = "suppression_list"
	SuppressionRemove    Action = "suppression_remove"
	SuppressionImport    Action = "suppression_import"
	AgentTokenIssue      Action = "agent_token_issue"
	AgentTokenList       Action = "agent_token_list"
	AgentTokenRevoke     Action = "agent_token_revoke"
	LocalAIManage        Action = "local_ai_manage"
)

// Only trusted adapters construct principals: UI login context or verified MCP
// token storage. Never decode these fields from a business request body.
type Principal struct {
	Channel   string
	AccountID int64
	ClientID  string
	TokenID   int64
	Scopes    []string
}

var ErrActionDenied = errors.New("action is not permitted")

func AgentActions() []Action {
	actions := append(append([]Action{SuppressionCheck, SuppressionAdd, TaskOverview, APIOverviewStats, TaskSendCountSummary, MailHealthSummary}, SourcingAgentActions()...), WhatsAppAgentActions()...)
	return append(append(append(actions, WhatsAppAcquisitionAgentActions()...), DraftAgentActions()...), CustomerAuditAgentActions()...)
}

func IsAgentAction(action Action) bool {
	for _, known := range AgentActions() {
		if action == known {
			return true
		}
	}
	return false
}

func knownAction(action Action) bool {
	if IsTaxonomyAction(action) || IsSourcingMailAction(action) || IsAgentAction(action) || IsWhatsAppAction(action) || IsWhatsAppAcquisitionAction(action) {
		return true
	}
	switch action {
	case SuppressionList, SuppressionRemove, SuppressionImport, AgentTokenIssue, AgentTokenList, AgentTokenRevoke, SourcingCompaniesApprove, SourcingCustomsDefault, LocalAIManage:
		return true
	}
	return false
}

func hasScope(scopes []string, action Action) bool {
	for _, scope := range scopes {
		if scope == string(action) {
			return true
		}
	}
	return false
}

// Authorize retains legacy UI policy with BM4 off, but never gives MCP a
// legacy bypass. MCP scope, token and active roles are read on every action.
func Authorize(ctx context.Context, db gdb.DB, principal Principal, action Action) error {
	if action == MailHealthSummary && !MailHealthAvailable() {
		return ErrActionDenied
	}
	if (IsTaxonomyAction(action) || IsSourcingMailAction(action)) && principal.Channel != "ui" {
		return ErrActionDenied
	}
	if acquisitionDenied(principal, action) || importDenied(principal, action) {
		return ErrActionDenied
	}
	if IsDraftAction(action) && (principal.Channel != "mcp" || !DraftAuthoringAvailable() || !ValidDraftProfile(principal.ClientID, principal.Scopes)) {
		return ErrActionDenied
	}
	if IsCustomerAuditAction(action) && (principal.Channel != "mcp" || !CustomerAuditMCPAvailable() || !ValidCustomerAuditProfile(principal.ClientID, principal.Scopes)) {
		return ErrActionDenied
	}
	if IsCustomerAuditExecAction(action) && !CustomerAuditExecAvailable() {
		return ErrActionDenied
	}
	if IsLocalSearchAction(action) && (principal.Channel != "mcp" || !LocalSearchAvailable() || !(IsSearchClient(principal.ClientID) || IsAcquisitionClient(principal.ClientID))) {
		return ErrActionDenied
	}
	if principal.Channel == "mcp" && (!ValidAgentScopeProfile(principal.ClientID, principal.Scopes) || (UsesLocalSearchScopes(principal.Scopes) && !IsLocalSearchAction(action) && !IsAcquisitionClient(principal.ClientID))) {
		return ErrActionDenied
	}
	if !knownAction(action) {
		return ErrActionDenied
	}
	if action == LocalAIManage && (principal.Channel != "ui" || !Enabled() || os.Getenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED") != "true") {
		return ErrActionDenied
	}
	if IsWhatsAppAcquisitionAction(action) && !WhatsAppAcquisitionAvailable() {
		return ErrActionDenied
	}
	if IsWhatsAppAction(action) && !WhatsAppAvailable() {
		return ErrActionDenied
	}
	if IsAIAction(action) && os.Getenv("BILLIONMAIL_OKWHIP_U5_ENABLED") != "true" {
		return ErrActionDenied
	}
	if IsSearchAction(action) && os.Getenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED") != "true" {
		return ErrActionDenied
	}
	if IsSourcingAction(action) && (os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") != "true" || !Enabled() || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true") {
		return ErrActionDenied
	}
	if action == AgentTokenIssue || action == AgentTokenList || action == AgentTokenRevoke {
		if principal.Channel != "ui" || !Enabled() || os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" {
			return ErrActionDenied
		}
	}
	if principal.Channel == "ui" && !Enabled() {
		return nil
	}
	if db == nil || principal.AccountID <= 0 {
		return ErrActionDenied
	}
	roles, err := ActiveRoles(ctx, db, principal.AccountID)
	if err != nil {
		return ErrActionDenied
	}
	if principal.Channel == "ui" {
		if HasRole(roles, "admin") {
			return nil
		}
		if HasRole(roles, "readonly") && (action == TaskOverview || action == APIOverviewStats || action == TaskSendCountSummary) {
			return nil
		}
		return ErrActionDenied
	}
	if principal.Channel != "mcp" || os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" || !Enabled() || !IsAgentAction(action) || !HasRole(roles, "agent") || principal.TokenID <= 0 || !hasScope(principal.Scopes, action) {
		return ErrActionDenied
	}
	row, err := db.GetOne(ctx, `SELECT scopes FROM okwhip_agent_tokens WHERE id=? AND account_id=? AND client_id=? AND revoked_at=0 AND expires_at>?`, principal.TokenID, principal.AccountID, principal.ClientID, time.Now().Unix())
	if err != nil || row.IsEmpty() {
		return ErrActionDenied
	}
	var scopes []string
	if json.Unmarshal(row["scopes"].Bytes(), &scopes) != nil || !hasScope(scopes, action) || !ValidAgentScopeProfile(principal.ClientID, scopes) || UsesLocalSearchScopes(scopes) != UsesLocalSearchScopes(principal.Scopes) {
		return ErrActionDenied
	}
	return nil
}
