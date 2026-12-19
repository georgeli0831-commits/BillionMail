package bulkmail

import (
	"strings"
	"testing"
)

func TestCampaignBodyTextIsInert(t *testing.T) {
	body, err := campaignHTML(`<html><head><title>Hidden</title></head><body>
<style>.hidden {}</style><!--Private--><script>doBadThings()</script><p>Hi &amp; welcome<br>Example</p><p><a href="https://site.invalid/quote">View</a><img src="https://track.invalid" alt="Catalog"></p></body></html>`, "100 Example & Co")
	if err != nil {
		t.Fatal(err)
	}
	text, err := campaignBodyText(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Hi & welcome\nExample", "View [https://site.invalid/quote]", "[Catalog]", "100 Example & Co", "Unsubscribe [个人退订链接，发送时生成]"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %s in %q", part, text)
		}
	}
	for _, part := range []string{"Hidden", ".hidden", "Private", "doBadThings", "track.invalid", "__OKWHIP", "<img", "<script"} {
		if strings.Contains(text, part) {
			t.Errorf("unexpected %q", part)
		}
	}
}
