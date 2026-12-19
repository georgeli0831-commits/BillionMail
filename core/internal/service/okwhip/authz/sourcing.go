package authz

import "os"

const (
	SourcingBatchCompanies           Action = "sourcing_batch_companies"
	SourcingBatchMailPreview         Action = "sourcing_batch_mail_preview"
	SourcingBatchMailManualPreview   Action = "sourcing_batch_mail_manual_preview"
	SourcingBatchMailManualSubmit    Action = "sourcing_batch_mail_manual_submit"
	SourcingBatchMailReviewSubmit    Action = "sourcing_batch_mail_review_submit"
	SourcingBatchMailReviewList      Action = "sourcing_batch_mail_review_list"
	SourcingBatchMailReviewGet       Action = "sourcing_batch_mail_review_get"
	SourcingBatchMailConsentGet      Action = "sourcing_batch_mail_consent_get"
	SourcingBatchMailConsentRecord   Action = "sourcing_batch_mail_consent_record"
	SourcingBatchMailConsentRevoke   Action = "sourcing_batch_mail_consent_revoke"
	SourcingBatchMailCampaignPreview Action = "sourcing_batch_mail_campaign_preview"
	SourcingBatchMailCampaignQueue   Action = "sourcing_batch_mail_campaign_queue"
	SourcingBatchesList              Action = "sourcing_batches_list"
	SourcingCustomsDefault           Action = "sourcing_customs_default"
	SourcingStrategiesList           Action = "sourcing_strategies_list"
	SourcingStrategiesGet            Action = "sourcing_strategies_get"
	SourcingStrategiesCreate         Action = "sourcing_strategies_create"
	SourcingStrategiesUpdate         Action = "sourcing_strategies_update"
	SourcingCompaniesList            Action = "sourcing_companies_list"
	SourcingCompaniesGet             Action = "sourcing_companies_get"
	SourcingCompaniesCreate          Action = "sourcing_companies_create"
	SourcingCompaniesUpdate          Action = "sourcing_companies_update"
	SourcingCompaniesExclude         Action = "sourcing_companies_exclude"
	SourcingEvidenceAdd              Action = "sourcing_evidence_add"
	SourcingContactsAdd              Action = "sourcing_contacts_add"
	SourcingImportPreview            Action = "sourcing_import_preview"
	SourcingImportCommit             Action = "sourcing_import_commit"
	SourcingCompaniesApprove         Action = "sourcing_companies_approve"
)

// Newly added scopes are never added to an existing token. Token issuance must
// explicitly select each action; approval remains a UI-only owner action.
func SourcingAgentActions() []Action {
	actions := append([]Action{SourcingBatchesList, SourcingBatchCompanies, SourcingStrategiesList, SourcingStrategiesGet, SourcingStrategiesCreate, SourcingStrategiesUpdate,
		SourcingCompaniesList, SourcingCompaniesGet, SourcingCompaniesCreate, SourcingCompaniesUpdate,
		SourcingCompaniesExclude, SourcingEvidenceAdd, SourcingContactsAdd, SourcingImportPreview, SourcingImportCommit}, SearchAgentActions()...)
	return append(append(actions, AIAgentActions()...), LocalSearchAgentActions()...)
}

func IsSourcingMailAction(action Action) bool {
	switch action {
	case SourcingBatchMailPreview, SourcingBatchMailManualPreview, SourcingBatchMailManualSubmit,
		SourcingBatchMailReviewSubmit, SourcingBatchMailReviewList, SourcingBatchMailReviewGet,
		SourcingBatchMailConsentGet, SourcingBatchMailConsentRecord, SourcingBatchMailConsentRevoke,
		SourcingBatchMailCampaignPreview, SourcingBatchMailCampaignQueue:
		return true
	}
	return false
}

func IsSourcingAction(action Action) bool {
	if IsTaxonomyAction(action) || IsSourcingMailAction(action) || action == SourcingCompaniesApprove || action == SourcingCustomsDefault {
		return true
	}
	for _, known := range SourcingAgentActions() {
		if known == action {
			return true
		}
	}
	return false
}

// The aggregate has its own read scope. Sourcing mail actions, including
// consent, queue and resume operations, remain restricted to the admin UI.
func MailHealthAvailable() bool {
	return Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") == "true"
}

func AvailableAgentActions() []Action {
	actions := []Action{}
	for _, action := range AgentActions() {
		if action == MailHealthSummary && !MailHealthAvailable() {
			continue
		}
		if IsDraftAction(action) && !DraftAuthoringAvailable() {
			continue
		}
		if IsCustomerAuditAction(action) && !CustomerAuditMCPAvailable() {
			continue
		}
		if IsCustomerAuditExecAction(action) && !CustomerAuditExecAvailable() {
			continue
		}
		if IsLocalSearchAction(action) && !LocalSearchAvailable() {
			continue
		}
		if IsWhatsAppAcquisitionAction(action) && !WhatsAppAcquisitionAvailable() {
			continue
		}
		if IsWhatsAppAction(action) && !WhatsAppAvailable() {
			continue
		}
		if IsAIAction(action) && os.Getenv("BILLIONMAIL_OKWHIP_U5_ENABLED") != "true" {
			continue
		}
		if IsSearchAction(action) && os.Getenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED") != "true" {
			continue
		}
		if !IsSourcingAction(action) || os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") == "true" {
			actions = append(actions, action)
		}
	}
	return actions
}
