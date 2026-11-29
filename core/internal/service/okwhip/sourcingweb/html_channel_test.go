package sourcingweb

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestVisibleOfficialWhatsAppAnchorRetainsCitableHref(t *testing.T) {
	input := `<p>Public contacts</p><a href="https://wa.me/12025550100?text=Hello%20buyer">WhatsApp</a><a href="https://wa.me/12025550101"><img alt="WhatsApp"></a>`
	text, err := htmlText(context.Background(), []byte(input))
	if err != nil || !strings.Contains(text, "https://wa.me/12025550100?text=Hello%20buyer") || !strings.Contains(text, "https://wa.me/12025550101") {
		t.Fatal("visible official href was not preserved", err)
	}
}

func TestHiddenOrNonOfficialWhatsAppAnchorsNeverBecomeEvidenceText(t *testing.T) {
	for _, input := range []string{
		`<script><a href="https://wa.me/12025550100">hidden</a></script>`,
		`<svg><a href="https://wa.me/12025550100">hidden</a></svg>`,
		`<div aria-hidden="true"><a href="https://wa.me/12025550100">hidden</a></div>`,
		`<a hidden href="https://wa.me/12025550100">hidden</a>`,
		`<a style="display:none" href="https://wa.me/12025550100">hidden</a>`,
		`<a href="https://wa.me/12025550100"><span hidden>hidden</span></a>`,
		`<a href="https://wa.me/12025550100"><img hidden></a>`,
		`<a href="https://wa.me.evil.invalid/12025550100">contact</a>`,
		`<a href="https://wa.me/+12025550100">contact</a>`,
	} {
		text, err := htmlText(context.Background(), []byte(input))
		if err != nil || strings.Contains(text, "wa.me") {
			t.Fatal("hidden/nonofficial href leaked", err)
		}
	}
}

func TestAdditionalWhatsAppHrefTextBoundedAtTwenty(t *testing.T) {
	var input strings.Builder
	for n := 0; n < 25; n++ {
		fmt.Fprintf(&input, `<a href="https://wa.me/1202555%04d">contact</a>`, n)
	}
	text, err := htmlText(context.Background(), []byte(input.String()))
	if err != nil || strings.Count(text, "https://wa.me/") != 20 {
		t.Fatal("unbounded added href citations", err)
	}
}
