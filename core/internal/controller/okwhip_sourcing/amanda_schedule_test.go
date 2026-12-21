package okwhip_sourcing

import (
	"context"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/outreach"
)

func TestAmandaScheduleHTTPBoundary(t *testing.T) {
	const draft = `{"review_id":2,"send_at":1900000000,"batch_reviewed":true,"recipients":["buyer@example.invalid"],"subject":"Hello","body":"Catalog"}`
	const create = `{"action":"create","confirmed":true,"fingerprint":"proof","draft":` + draft + `}`
	const copyJSON = `{"recipient":"buyer@example.invalid","subject":"Sample","body":"text"}`
	for _, valid := range []string{
		create, `{"action":"list"}`, `{"action":"cancel","id":1}`,
		`{"action":"create","draft":{"personalized":[` + strings.Repeat(strings.Replace(copyJSON, "text", strings.Repeat("文", 8000), 1)+",", 16) + copyJSON + `]}}`,
	} {
		if decodeHealth([]byte(valid), &outreach.AmandaScheduleRequest{}) != nil {
			t.Fatal("valid schedule envelope rejected")
		}
	}
	for _, bad := range []string{
		`{"action":"list","actor":4}`, `{"action":"cancel","id":1,"id":2}`,
		`{"action":"create","draft":null}`, `{"action":"create","confirmed":1}`,
		`{"action":"create","draft":{"state":"completed"}}`,
		`{"action":"create","draft":{"sender":"a@example.invalid"}}`,
		`{"action":"create","draft":{"send_at":1,"send_at":2}}`,
		`{"action":"create","draft":{"Send_at":1}}`,
		`{"action":"create","draft":{"personalized":[{"Body":"alias"}]}}`,
		`{"action":"create","draft":{"body":"` + strings.Repeat(" ", 384<<10) + `","personalized":[` + copyJSON + `]}}`,
		`{"action":"create","draft":{"personalized":[{"body":"` + strings.Repeat(" ", 1<<20) + `"}]}}`,
	} {
		if decodeHealth([]byte(bad), &outreach.AmandaScheduleRequest{}) == nil {
			t.Fatal("unauthorized, malformed or oversized schedule")
		}
	}
	if decodeHealth([]byte(draft), &outreach.AmandaDraft{}) != nil || decodeHealth([]byte(draft), &amandaConfirmRequest{}) == nil {
		t.Fatal("scheduled draft must be previewable but rejected by immediate dispatch")
	}
	if r, err := healthAdmin(context.Background(), outreach.AmandaSchedule); err != nil || r.Code != 403 || r.Success {
		t.Fatal("scheduling accessible without an authenticated console session")
	}
}
