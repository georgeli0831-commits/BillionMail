package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/rbac"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestManagedMailTestBatchSessionRejectsAPITokens(t *testing.T) {
	claims := &rbac.JWTCustomClaims{AccountId: 12, RegisteredClaims: jwt.RegisteredClaims{Subject: "access_token"}}
	if !isTestBatchSession(claims, 12) || isTestBatchSession(claims, 13) || isTestBatchSession(nil, 12) {
		t.Fatal("only an access token for the authenticated owner may send a test batch")
	}
	claims.Subject = "api_token"
	claims.ApiToken = true
	if isTestBatchSession(claims, 12) {
		t.Fatal("the automation API token must not send a test batch")
	}
}

func validTestBatch() *v1.SendTestEmailBatchReq {
	return &v1.SendTestEmailBatchReq{
		Addresser: "test@example.invalid", Subject: "  Test preview  ",
		Recipients: []string{"One@example.invalid", "two@example.invalid", "three@example.invalid"},
		TemplateId: 4, TemplateSHA256: strings.Repeat("a", 64),
		RequestID: "c48ed00b-7cb9-411a-9f3a-21b041d00dfa", Confirmed: true,
	}
}

func TestPrepareTestBatchBindsOwnerAndRecipients(t *testing.T) {
	req := validTestBatch()
	key, subject, recipients, err := prepareTestBatch(5, req)
	if err != nil || subject != "Test preview" || len(recipients) != 3 ||
		recipients[0].address != "One@example.invalid" || recipients[0].dispatchKey == recipients[1].dispatchKey {
		t.Fatal(key, subject, recipients, err)
	}
	sameKey, _, sameRecipients, err := prepareTestBatch(5, req)
	if err != nil || sameKey != key || !slices.Equal(recipients, sameRecipients) {
		t.Fatal("retry did not preserve all dispatch keys")
	}
	differentKey, _, differentRecipients, err := prepareTestBatch(6, req)
	if err != nil || differentKey == key || differentRecipients[0].dispatchKey == recipients[0].dispatchKey {
		t.Fatal("dispatch keys did not separate owner accounts")
	}
}

func TestPrepareTestBatchRejectsInvalidWholeSelection(t *testing.T) {
	for name, change := range map[string]func(*v1.SendTestEmailBatchReq){
		"not confirmed": func(r *v1.SendTestEmailBatchReq) { r.Confirmed = false },
		"single":        func(r *v1.SendTestEmailBatchReq) { r.Recipients = r.Recipients[:1] },
		"four":          func(r *v1.SendTestEmailBatchReq) { r.Recipients = append(r.Recipients, "four@example.invalid") },
		"duplicate":     func(r *v1.SendTestEmailBatchReq) { r.Recipients[1] = "one@EXAMPLE.INVALID" },
		"invalid":       func(r *v1.SendTestEmailBatchReq) { r.Recipients[1] = "name <two@example.invalid>" },
		"header":        func(r *v1.SendTestEmailBatchReq) { r.Subject = "Hello\r\nNew Header" },
		"no preview":    func(r *v1.SendTestEmailBatchReq) { r.TemplateSHA256 = strings.Repeat("z", 64) },
		"unstable ID":   func(r *v1.SendTestEmailBatchReq) { r.RequestID = "invalid" },
	} {
		t.Run(name, func(t *testing.T) {
			req := validTestBatch()
			change(req)
			_, _, recipients, err := prepareTestBatch(5, req)
			if err == nil || recipients != nil {
				t.Fatal("bad batch passed full preflight")
			}
		})
	}
}

func TestDeliverTestBatchKeepsSuppressedBatchUntouched(t *testing.T) {
	_, _, recipients, _ := prepareTestBatch(5, validTestBatch())
	blocked := map[string]*suppression.ErrSuppressed{recipients[1].address: {}}
	results := deliverTestBatch(context.Background(), recipients, blocked,
		func(context.Context, testBatchRecipient) v1.TestEmailBatchRecipient {
			t.Fatal("preflight blocking one inbox must prevent every new send")
			return v1.TestEmailBatchRecipient{}
		},
		func(_ context.Context, item testBatchRecipient, fallback v1.TestEmailBatchRecipient) v1.TestEmailBatchRecipient {
			if item == recipients[0] {
				fallback.Status, fallback.ProviderID = "accepted", "earlier-confirmed-acceptance"
			}
			return fallback
		})
	if len(results) != 3 || results[0].Status != "accepted" || results[1].Status != "blocked" || results[2].Status != "not_attempted" {
		t.Fatal(results)
	}
}

func TestDeliverTestBatchReportsEachInboxAndStopsOnRateLimit(t *testing.T) {
	_, _, recipients, _ := prepareTestBatch(5, validTestBatch())
	var called []string
	results := deliverTestBatch(context.Background(), recipients, nil,
		func(_ context.Context, item testBatchRecipient) v1.TestEmailBatchRecipient {
			called = append(called, item.address)
			status := "accepted"
			if item == recipients[1] {
				status = "not_attempted"
			}
			return v1.TestEmailBatchRecipient{Recipient: item.address, Status: status}
		},
		func(_ context.Context, _ testBatchRecipient, fallback v1.TestEmailBatchRecipient) v1.TestEmailBatchRecipient {
			return fallback
		})
	if !slices.Equal(called, []string{recipients[0].address, recipients[1].address}) ||
		len(results) != 3 || results[0].Status != "accepted" || results[2].Status != "not_attempted" {
		t.Fatalf("called %v results %v", called, results)
	}
}
