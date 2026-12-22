package okwhip_sourcing

import (
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreach"
	"context"
	"testing"
)

func TestEngagementBoundaries(t *testing.T) {
	var confirm amandaConfirmRequest
	if decodeHealth([]byte(`{"tracking":true}`), &confirm) != nil || !confirm.Tracking {
		t.Fatal("tracking flag")
	}
	for _, invalid := range []string{`{"tracking":1}`, `{"tracking":true,"tracking":false}`, `{"tracked_slots":[1]}`, `{"tracking":{"open":"forged"}}`} {
		if decodeHealth([]byte(invalid), &amandaConfirmRequest{}) == nil || decodeHealth([]byte(invalid), &outreach.AmandaDraft{}) == nil {
			t.Fatal("invalid tracking envelope")
		}
	}
	if decodeHealth([]byte(`{"domains":["example.invalid"]}`), &outreach.AmandaDomainCheckInput{}) != nil ||
		decodeHealth([]byte(`{"email":"test@example.invalid"}`), &outreach.AmandaDomainCheckInput{}) == nil {
		t.Fatal("domain input")
	}
	if decodeHealth([]byte(`{}`), &outreach.AmandaSendIndexInput{}) != nil ||
		decodeHealth([]byte(`{"actor":1}`), &outreach.AmandaSendIndexInput{}) == nil {
		t.Fatal("report scope")
	}
}

func TestAmandaRequestBoundary(t *testing.T) {
	const valid = `{"review_id":1,"recipients":["user@example.invalid"],"subject":"quote","body":"details","batch_reviewed":true,"confirmed":true,"index":0,"fingerprint":"proof"}`
	var in amandaConfirmRequest
	if decodeHealth([]byte(valid), &in) != nil || in.Index == nil || *in.Index != 0 || !in.Confirmed || !in.BatchReviewed {
		t.Fatal("invalid dispatch contract")
	}
	direct := valid[:len(valid)-1] + `,"channel":"directmail","variants":["A","B"]}`
	if decodeHealth([]byte(direct), &in) != nil || in.Channel != "directmail" || len(in.Variants) != 2 {
		t.Fatal("campaign fields lost")
	}
	for _, extra := range []string{`"stop_at":1`, `"directmail_from":"other@example.invalid"`, `"directmail_ready":true`, `"agent":1`, `"actor":1`, `"requested":true`, `"BatchReviewed":true`, `"index":1`, `"provider":"resend"`, `"reply_to":"other@example.invalid"`, `"footer":"other"`, `"sender":"other"`} {
		if decodeHealth([]byte(valid[:len(valid)-1]+","+extra+"}"), &amandaConfirmRequest{}) == nil {
			t.Fatal("unsafe dispatch field accepted")
		}
	}
	if decodeHealth([]byte(valid), &outreach.AmandaDraft{}) == nil {
		t.Fatal("preview accepted a confirmation")
	}
}

func TestAmandaReplyRequestBoundary(t *testing.T) {
	const ok = `{"thread_id":"ws-00112233445566778899aabbccddeeff","body":"Thanks","fingerprint":"proof","confirmed":true}`
	if decodeHealth([]byte(ok), &outreach.AmandaReplyConfirm{}) != nil {
		t.Fatal("invalid reply schema")
	}
	for _, extra := range []string{`"to":"other@example.invalid"`, `"reply_to":"other@example.invalid"`, `"subject":"changed"`, `"actor":99`, `"thread_id":"other"`, `"sender":"alternate"`} {
		if decodeHealth([]byte(ok[:len(ok)-1]+","+extra+"}"), &outreach.AmandaReplyConfirm{}) == nil {
			t.Fatal("client controlled identity or header")
		}
	}
	if decodeHealth([]byte(ok), &outreach.AmandaReplyInput{}) == nil {
		t.Fatal("preview accepted confirmation")
	}
	if decodeHealth([]byte(`{"sync":true,"email":"wrong@example.invalid"}`), &outreach.AmandaThreadsInput{}) == nil {
		t.Fatal("arbitrary mailbox")
	}
}

func TestAdminOnlyHealthRequests(t *testing.T) {
	for _, raw := range []string{`{"admin":true}`, `{"email":"one","email":"two"}`, `{"Password":"wrong"}`, `null`} {
		if decodeHealth([]byte(raw), &mailboxRequest{}) == nil {
			t.Fatal("invalid settings accepted")
		}
	}
	for _, raw := range []string{`{"candidate":{"verified":true,"verified":false}}`, `{"candidate":{"email":"one","actor":1}}`, `{"candidate":null}`} {
		if decodeHealth([]byte(raw), &outreach.Input{}) == nil {
			t.Fatal("invalid candidate accepted")
		}
	}
	res, err := healthAdmin(context.Background(), mailhealth.Record)
	if err != nil || res.Code != 403 || res.Success {
		t.Fatal("missing session accepted")
	}
}
