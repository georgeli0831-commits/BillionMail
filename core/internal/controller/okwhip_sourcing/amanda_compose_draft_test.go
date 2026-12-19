package okwhip_sourcing

import (
	"context"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/outreach"
)

func TestAmandaComposeDraftHTTPBoundary(t *testing.T) {
	const prefix = `{"action":"save","channel":"single","version":0,"body_mode":"html","body":"`
	raw := []byte(prefix + strings.Repeat("🙂", 150000) + `"}`)
	var in outreach.AmandaComposeDraftInput
	if decodeHealth(raw, &in) != nil || in.Version == nil || *in.Version != 0 || len(in.Body) != 600000 {
		t.Fatal("valid multibyte single draft blocked by a dispatch-size limit")
	}
	if decodeHealth([]byte(prefix+strings.Repeat(" ", 1<<20)+`"}`), &in) == nil {
		t.Fatal("unbounded draft request accepted")
	}
	// The larger editor envelope must never apply to dispatch or settings.
	if decodeHealth([]byte(`{"body":"`+strings.Repeat(" ", 384<<10)+`"}`), &amandaConfirmRequest{}) == nil ||
		decodeHealth([]byte(`{"email":"`+strings.Repeat(" ", 48<<10)+`"}`), &mailboxRequest{}) == nil {
		t.Fatal("existing security limits widened")
	}
	if decodeHealth([]byte(`{}`), &outreach.AmandaSendIndexInput{}) != nil ||
		decodeHealth([]byte(`{"actor":7}`), &outreach.AmandaSendIndexInput{}) == nil {
		t.Fatal("index must accept only an empty request")
	}
	if r, err := healthAdmin(context.Background(), outreach.AmandaComposeDraft); err != nil || r.Code != 403 || r.Success {
		t.Fatal("draft accessible without an authenticated console session")
	}
	if r, err := healthAdmin(context.Background(), outreach.AmandaSendIndex); err != nil || r.Code != 403 || r.Success {
		t.Fatal("index accessible without an authenticated console session")
	}
}
