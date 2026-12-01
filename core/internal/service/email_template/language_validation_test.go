package email_template

import (
	"os"
	"strings"
	"testing"
)

func TestTranslationChineseWithUnchangedProtectedPartsIsAccepted(t *testing.T) {
	doc, err := ExtractTranslation(`<p>For buyers 21+ · 8 g · 24 pack · E942 · 99.9% · sales@example.invalid</p><a href="https://example.invalid/24" title="Product 24">View {{printf "%s" .Name}}</a><img src="original.png" alt="24-pack product">`)
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Texts()
	for i := range items {
		items[i].Text = "中文译文 " + items[i].Text
	}
	translated, err := doc.Apply(translationOutput(items))
	if err != nil || !strings.Contains(translated, `href="https://example.invalid/24"`) || !strings.Contains(translated, `src="original.png"`) || !strings.Contains(translated, `{{printf "%s" .Name}}`) {
		t.Fatal("Chinese with exact protected facts must preserve HTML and native actions", err)
	}
	items = doc.Texts()
	items[0].Text = strings.Replace(items[0].Text, "21+", "21岁以上", 1)
	if _, err := doc.Apply(translationOutput(items)); err == nil {
		t.Fatal("changing the protected age expression must remain rejected")
	}
}

// Optional explicit offline input supplied by the release owner. The test never
// prints the source or translated text, reads API settings or calls a model.
func TestTranslationReleaseHTMLFixturePreservesStructure(t *testing.T) {
	path := os.Getenv("EMAIL_LANGUAGE_HTML_FIXTURE")
	if path == "" {
		t.Skip("set EMAIL_LANGUAGE_HTML_FIXTURE to the local email HTML under acceptance")
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("read explicit local HTML fixture:", err)
	}
	doc, err := ExtractTranslation(string(source))
	if err != nil {
		t.Fatal("extract explicit local HTML fixture:", err)
	}
	items := doc.Texts()
	protectedCount := 0
	for i := range items {
		protectedCount += len(protectedParts(items[i].Text))
		items[i].Text = "中文译文 " + items[i].Text
	}
	translated, err := doc.Apply(translationOutput(items))
	if err != nil {
		t.Fatal("unchanged facts in synthetic Chinese output were rejected:", err)
	}
	// Remove only the inserted synthetic prose; every original byte, including
	// the four image URLs, styles, links and unsubscribe action, must remain.
	if strings.ReplaceAll(translated, "中文译文 ", "") != string(source) {
		// Apply intentionally canonicalizes HTML entities in translated spans.
		identity, identityErr := doc.Apply(translationOutput(doc.Texts()))
		if identityErr != nil || strings.ReplaceAll(translated, "中文译文 ", "") != identity {
			t.Fatal("synthetic output changed source bytes outside translatable text")
		}
	}
	if strings.Count(translated, "<img ") != strings.Count(string(source), "<img ") {
		t.Fatal("image count changed")
	}
	t.Logf("offline HTML: spans=%d protected_parts=%d images=%d source_bytes=%d output_bytes=%d", len(items), protectedCount, strings.Count(translated, "<img "), len(source), len(translated))
}
