package customeraudit

import (
	"os"
	"strings"
	"testing"
)

func TestEveryQualityReasonHasAChineseLabel(t *testing.T) {
	raw, err := os.ReadFile("../../../../frontend/src/views/outreach/audit/labels.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range QualityReasons {
		if !strings.Contains(string(raw), "\t"+reason+": '") {
			t.Fatalf("no label for %s", reason)
		}
	}
}

func TestQualityRulesOnSyntheticValues(t *testing.T) {
	for email, ok := range map[string]bool{"a@b.example": true, "bad@@x": false, "not-an-email": false, "a@b": false, " a@b.co ": true} {
		if validEmail(email) != ok {
			t.Fatalf("validEmail(%q)", email)
		}
	}
	if !sameSite("mail.acme.example", "acme.example") || !sameSite("acme.example", "www.acme.example") || sameSite("gmail.com", "acme.example") {
		t.Fatal("sameSite")
	}
}
