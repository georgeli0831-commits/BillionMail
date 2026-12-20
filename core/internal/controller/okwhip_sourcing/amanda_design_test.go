package okwhip_sourcing

import (
	"reflect"
	"testing"

	"billionmail-core/internal/service/okwhip/outreach"
)

func TestAmandaDesignHTTPBoundary(t *testing.T) {
	design := `{"theme":"forest","blocks":[{"kind":"letter"},{"kind":"image","text":"Kitchen","src":"https://images.example.com/cover.png"}]}`
	body := []byte(`{"design":` + design + `}`)
	var preview outreach.AmandaDraft
	var confirm amandaConfirmRequest
	var draft outreach.AmandaComposeDraftInput
	var batch outreach.AmandaBatchDraftInput
	if decodeHealth(body, &preview) != nil || decodeHealth(body, &confirm) != nil || decodeHealth(body, &draft) != nil ||
		decodeHealth([]byte(`{"draft":`+string(body)+`}`), &batch) != nil || preview.Design == nil || !preview.Design.Valid() || batch.Draft == nil ||
		!reflect.DeepEqual(preview.Design, confirm.Design) || !reflect.DeepEqual(draft.Design, preview.Design) || !reflect.DeepEqual(batch.Draft.Design, preview.Design) {
		t.Fatal("design must survive each draft, preview, confirm boundary")
	}
	if decodeHealth(body, &outreach.AmandaReplyInput{}) == nil || decodeHealth(body, &outreach.AmandaReplyConfirm{}) == nil ||
		decodeHealth(body, &outreach.AmandaAIDraftInput{}) == nil {
		t.Fatal("design outside owner compose route")
	}
	for _, bad := range []string{
		`null`, `{"theme":"forest","Theme":"navy"}`, `{"blocks":[{"kind":"text","text":"hi","text":"bye"}]}`,
		`{"blocks":[{"kind":"letter","html":"<br>"}]}`, `{"blocks":[{"kind":"letter","href":null}]}`, `{"footer":"override"}`,
	} {
		b := []byte(`{"design":` + bad + `}`)
		if decodeHealth(b, &outreach.AmandaDraft{}) == nil || decodeHealth(b, &amandaConfirmRequest{}) == nil ||
			decodeHealth(b, &outreach.AmandaComposeDraftInput{}) == nil || decodeHealth([]byte(`{"draft":`+string(b)+`}`), &outreach.AmandaBatchDraftInput{}) == nil {
			t.Fatal("ambiguous design accepted")
		}
	}
}
