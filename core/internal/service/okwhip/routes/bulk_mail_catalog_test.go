package routes

import (
	"context"
	"errors"
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
)

func TestBulkMailReviewRoutesRemainUIOnly(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	on, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for operation, action := range map[string]authz.Action{
		"mail_preview":          authz.SourcingBatchMailPreview,
		"mail_manual_preview":   authz.SourcingBatchMailManualPreview,
		"mail_manual_submit":    authz.SourcingBatchMailManualSubmit,
		"mail_review_submit":    authz.SourcingBatchMailReviewSubmit,
		"mail_review_list":      authz.SourcingBatchMailReviewList,
		"mail_review_get":       authz.SourcingBatchMailReviewGet,
		"mail_consent_get":      authz.SourcingBatchMailConsentGet,
		"mail_consent_record":   authz.SourcingBatchMailConsentRecord,
		"mail_consent_revoke":   authz.SourcingBatchMailConsentRevoke,
		"mail_campaign_preview": authz.SourcingBatchMailCampaignPreview,
		"mail_campaign_queue":   authz.SourcingBatchMailCampaignQueue,
	} {
		path := "/api/okwhip/v1/sourcing/batches/" + operation
		if off.Contains("POST", path) || !on.Contains("POST", path) || on.Contains("GET", path) ||
			authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) {
			t.Fatal("group mail route escaped admin UI policy", path)
		}
		if authz.IsAgentAction(action) || !errors.Is(authz.Authorize(context.Background(), nil,
			authz.Principal{Channel: "mcp", AccountID: 1}, action), authz.ErrActionDenied) {
			t.Fatal("group mail action reached MCP profile", action)
		}
	}
}

func TestABMailOperationsRequireAdminUI(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	on, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"status", "prepare", "preview", "queue", "proof", "close"} {
		path := "/api/okwhip/v1/sourcing/batches/mail_ab_" + action
		if off.Contains("POST", path) || !on.Contains("POST", path) || on.Contains("GET", path) ||
			authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) {
			t.Fatal("A/B operation escaped authenticated admin UI", path)
		}
	}
}

func TestAmandaScheduleRequiresAdminUI(t *testing.T) {
	const path = "/api/okwhip/v1/sourcing/batches/mail_amanda_schedule"
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	on, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	if off.Contains("POST", path) || !on.Contains("POST", path) || on.Contains("GET", path) ||
		authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) {
		t.Fatal("scheduling escaped the authenticated admin UI")
	}
}
