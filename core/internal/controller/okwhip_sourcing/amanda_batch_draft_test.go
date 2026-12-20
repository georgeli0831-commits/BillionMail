package okwhip_sourcing

import (
	"context"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/outreach"
)

func TestAmandaBatchDraftHTTPBoundary(t *testing.T) {
	const prefix = `{"action":"save","review_ids":[3,4],"version":0,"draft":{"recipients":["buyer@example.invalid"],"individual":true,"copies":[{"recipient":"buyer@example.invalid","subject":"Draft","body":"`
	const suffix = `"}]}}`
	var input outreach.AmandaBatchDraftInput
	if decodeHealth([]byte(prefix+strings.Repeat("文", 30000)+suffix), &input) != nil || input.Version == nil || len(input.Draft.Copies) != 1 {
		t.Fatal("nested multilingual drafts must fit the draft envelope")
	}
	for _, invalid := range []string{
		prefix + strings.Repeat(" ", 1<<20) + suffix,
		prefix + `text","Body":"alias` + suffix,
		prefix + `text","body":"duplicate` + suffix,
		`{"action":"mark","actor":7}`,
		`{"action":"save","draft":{"confirmed":true}}`,
		`{"action":"save","draft":{"fingerprint":"proof"}}`,
	} {
		if decodeHealth([]byte(invalid), &outreach.AmandaBatchDraftInput{}) == nil {
			t.Fatal("unauthorized or malformed batch draft")
		}
	}
	if r, err := healthAdmin(context.Background(), outreach.AmandaBatchDraft); err != nil || r.Code != 403 || r.Success {
		t.Fatal("batch drafts accessible without an authenticated console session")
	}
}
