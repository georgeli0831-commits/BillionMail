package okwhip_sourcing

import (
	"billionmail-core/internal/service/okwhip/outreach"
	"context"
	"testing"
)

func TestAmandaPersonalHTTP(t *testing.T) {
	valid := []byte(`{"review_id":10,"recipients":["a@example.invalid"],"subject":"S","body":"B","personalized":[{"recipient":"a@example.invalid","subject":"S1","body":"B1"}]}`)
	var confirm amandaConfirmRequest
	var preview outreach.AmandaDraft
	if decodeHealth(valid, &confirm) != nil || decodeHealth(valid, &preview) != nil || len(confirm.Personalized) != 1 || len(preview.Personalized) != 1 || confirm.Personalized[0] != preview.Personalized[0] {
		t.Fatal("HTTP fields lost")
	}
	for _, bad := range []string{`{"personalized":[{"recipient":"a","recipient":"b"}]}`, `{"personalized":[{"recipient":"a","BCC":"c"}]}`, `{"personalized":[null]}`, `{"personalized":null}`} {
		if decodeHealth([]byte(bad), &confirm) == nil || decodeHealth([]byte(bad), &preview) == nil {
			t.Fatal("unsafe personalization field")
		}
	}
	for _, bad := range []string{`{"email":"a@example.invalid"}`, `{"prompt":"inbox"}`, `{"body":"private"}`, `{"scenario":"intro","scenario":"reply"}`, `{"subject":"hello"}`, `{"token":"x"}`} {
		if decodeHealth([]byte(bad), &outreach.AmandaAIDraftInput{}) == nil {
			t.Fatal("unauthorized draft data")
		}
	}
	r, err := (&ControllerV1{}).MailAmandaAIDraft(context.Background(), nil)
	if err != nil || r.Code != 403 || r.Success {
		t.Fatal("unauthenticated model request")
	}
}
