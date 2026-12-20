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

func TestAmandaGroupProfilesHTTPBoundary(t *testing.T) {
	const prefix = `{"action":"profiles","group_id":1,"version":1,"confirmed":true,"profiles":[`
	const member = `{"email":"buyer@example.invalid","contact":"Alice","company":"Example"}`
	var in outreach.AmandaGroupInput
	if decodeHealth([]byte(prefix+member+`]}`), &in) != nil || len(in.Profiles) != 1 || in.Profiles[0].Contact != "Alice" {
		t.Fatal("valid nested profile")
	}
	for _, entry := range []string{`null`, `{"actor": 7}`, `{"Email":"other"}`, `{"company":null}`, `{"company":"A","company":"B"}`, `{"phone":"not requested"}`} {
		if decodeHealth([]byte(prefix+entry+`]}`), &outreach.AmandaGroupInput{}) == nil {
			t.Fatal("unexpected profile field accepted")
		}
	}
	padded := strings.Repeat(" ", 384<<10)
	if decodeHealth([]byte(prefix+padded+member+`]}`), &outreach.AmandaGroupInput{}) != nil ||
		decodeHealth([]byte(padded+prefix+member+`]}`), &outreach.AmandaGroupInput{}) == nil ||
		decodeHealth([]byte(prefix+strings.Repeat(" ", 1<<20)+member+`]}`), &outreach.AmandaGroupInput{}) == nil {
		t.Fatal("profile envelope exceeded the bounded group contract")
	}
	if r, err := healthAdmin(context.Background(), outreach.AmandaGroups); err != nil || r.Code != 403 || r.Success {
		t.Fatal("groups accessible without a console session")
	}
}
