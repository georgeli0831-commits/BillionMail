package email_template

import (
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gview"
	"strings"
	"testing"
)

func translationOutput(items []TranslationText) string {
	b, _ := json.Marshal(map[string]any{"translations": items})
	return string(b)
}

func TestLanguageHTMLPreservesMarkupAndFacts(t *testing.T) {
	source := `<!doctype html><!--[if mso]><table><![endif]--><html lang="en"><style>.x{color:red}</style><body><a href="https://example.com/21?x={{id}}" style='color:#123'> Hello {{name}}, 580 g for 21+ customers. </a><img data-note='alt="fake"' src="https://cdn.test/a.jpg" alt="Our product" title='View product'><p translate="no">OK Whip 99.9%</p><script>skip()</script><p>联系 sales@example.com</p></body></html>`
	doc, err := ExtractTranslation(source)
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Texts()
	if len(items) != 5 {
		t.Fatalf("unexpected texts: %#v", items)
	}
	items[0].Text = "Bonjour"
	items[1].Text = ", 580 g pour les clients 21+."
	items[2].Text = "Notre produit"
	items[3].Text = "Voir le produit"
	items[4].Text = "Contact sales@example.com"
	got, err := doc.Apply(translationOutput(items))
	if err != nil {
		t.Fatal(err)
	}
	for _, exact := range []string{`<!--[if mso]><table><![endif]-->`, `<html lang="en">`, `<style>.x{color:red}</style>`, `href="https://example.com/21?x={{id}}" style='color:#123'`, `data-note='alt="fake"' src="https://cdn.test/a.jpg"`, `<p translate="no">OK Whip 99.9%</p>`, `<script>skip()</script>`, `alt="Notre produit" title='Voir le produit'`} {
		if !strings.Contains(got, exact) {
			t.Fatalf("protected markup changed %q: %s", exact, got)
		}
	}
	if !strings.Contains(source, "Hello") || !strings.Contains(got, "Bonjour") {
		t.Fatal("source/copy mismatch")
	}
}

func TestLanguageTranslationRejectsIncompleteOrAlteredFacts(t *testing.T) {
	doc, _ := ExtractTranslation(`<p>Food only 21+ {{name}} [Unsubscribe] 99.9% sales@test.com</p><p>Hello</p>`)
	valid := doc.Texts()
	for name, raw := range map[string]string{
		"missing":   `{"translations":[]}`,
		"duplicate": translationOutput([]TranslationText{valid[0], valid[0]}),
		"unknown":   `{"translations":[{"id":"x","text":"x"},{"id":"y","text":"y"}]}`,
		"markdown":  "```json\n{}\n```",
		"extra":     translationOutput(valid) + `{}`,
		"field":     `{"translations":[{"id":"t0","text":"x","html":"x"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := doc.Apply(raw); err == nil {
				t.Fatal("accepted invalid translation")
			}
		})
	}
	for _, replacement := range []string{"Food only 18+ {{name}} [Unsubscribe] 99.9% sales@test.com", "Food only 21+ {{name}} [Unsubscribe] 99% sales@test.com", "Food only 21+ {{other}} [Unsubscribe] 99.9% sales@test.com", "Food only 21+ {{name}} [Subscribe] 99.9% sales@test.com", "Food only 21+ {{name}} [Unsubscribe] 99.9% sales@other.com"} {
		items := append([]TranslationText(nil), valid...)
		items[0].Text = replacement
		if _, err := doc.Apply(translationOutput(items)); err == nil {
			t.Fatalf("changed protected fact accepted: %q", replacement)
		}
	}
}

func TestLanguageEscapesOutputAndSkipsProtectedNodes(t *testing.T) {
	doc, err := ExtractTranslation(`<img translate="no" alt="Skip" src="a"><p class="notranslate"><b>Skip 1</b><br>Skip 2</p><p>中文 &amp; café</p><pre><x>skip</x></pre>`)
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Texts()
	if len(items) != 1 {
		t.Fatalf("texts %#v", items)
	}
	// A translate=no image must exclude its own attributes, but never block
	// later siblings. Models cannot inject executable markup into text.
	items[len(items)-1].Text = `<img src=x onerror=alert()> & " test`
	got, err := doc.Apply(translationOutput(items))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `<img src=x`) || !strings.Contains(got, `&lt;img src=x onerror=alert()&gt;`) {
		t.Fatal(got)
	}
}

func TestLanguageAttributesAndBounds(t *testing.T) {
	doc, err := ExtractTranslation(`<p data-x="title='fake'" title="Real &amp; valid" alt=unquoted>Text</p>`)
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Texts()
	if len(items) != 2 || items[0].Text != "Real & valid" {
		t.Fatalf("lexer %#v", items)
	}
	for _, source := range []string{"", `<style>only css</style>`, `<p>{{name}} 123</p>`, strings.Repeat("x", 256<<10+1), "bad\x00html"} {
		if _, err := ExtractTranslation(source); err == nil {
			t.Fatal("accepted empty/oversized/nontext source")
		}
	}
}

func TestLanguagePreservesNativeActionsDuringRealGoFrameRendering(t *testing.T) {
	cases := map[string]string{
		"printf_quotes":             `<p>Hello {{printf "%s" .Name}}</p>`,
		"if_comparison":             `<p>Hello {{if eq .Name "Alice & Bob"}}team{{else}}friend{{end}}</p>`,
		"escaped_and_angle_strings": `<p>Hello {{printf "<b>%s</b> & quoted: \"x\"" .Name}}</p>`,
		"literal_closing_braces":    `<p>Hello {{printf ` + "`<%s> }} & \"x\"`" + ` .Name}}</p>`,
		"template_comment":          `<p>Hello {{/* source-only {{ nested }} comment */}}{{.Name}}</p>`,
		"attribute_boundaries":      `<a href='{{printf "https://example.com/%s?x=1&y=2" .ID}}' title='Hello {{printf "%s" .Name}}'><img src='{{printf "https://cdn.test/%s.png" .ID}}' alt='Hello {{printf "%s" .Name}}'>Hello {{if eq .Name "Alice & Bob"}}team{{else}}friend{{end}}</a>`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			view := gview.New()
			data := g.Map{"Name": "Alice & Bob", "ID": "SKU-580"}
			original, err := view.ParseContent(context.Background(), source, data)
			if err != nil {
				t.Fatalf("source invalid: %v", err)
			}
			doc, err := ExtractTranslation(source)
			if err != nil {
				t.Fatal(err)
			}
			items := doc.Texts()
			for i := range items {
				if strings.Contains(items[i].Text, "{{") || strings.Contains(items[i].Text, "%s") {
					t.Fatalf("native expression sent to model: %q", items[i].Text)
				}
				items[i].Text = strings.NewReplacer("Hello", "Bonjour", "team", "équipe", "friend", "ami").Replace(items[i].Text)
			}
			translated, err := doc.Apply(translationOutput(items))
			if err != nil {
				t.Fatal(err)
			}
			rendered, err := view.ParseContent(context.Background(), translated, data)
			if err != nil {
				t.Fatalf("translated native template failed: %v; %s", err, translated)
			}
			want := strings.NewReplacer("Hello", "Bonjour", "team", "équipe", "friend", "ami").Replace(original)
			if rendered != want {
				t.Fatalf("native expansion changed\ngot %s\nwant %s", rendered, want)
			}
			before, _ := nativeTemplateRanges(source)
			after, err := nativeTemplateRanges(translated)
			if err != nil || len(before) != len(after) {
				t.Fatal("actions changed", err)
			}
			for i, part := range before {
				if source[part.start:part.end] != translated[after[i].start:after[i].end] {
					t.Fatal("source bytes changed")
				}
			}
		})
	}
}

func TestLanguageNeverAllowsNewNativeActionsOrAttributeInjection(t *testing.T) {
	for _, source := range []string{`<p>Hello{{printf "%s" .Name}}</p>`, `<img alt='Hello {{printf "%s" .Name}}' src="original.png">`} {
		doc, err := ExtractTranslation(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{`Bonjour {{printf "%s" .Secret}}`, `Bonjour {{`, `Bonjour }}`, `Bonjour{`} {
			items := doc.Texts()
			items[0].Text = value
			if _, err := doc.Apply(translationOutput(items)); err == nil && strings.HasPrefix(source, "<p>") {
				t.Fatalf("new/combined action accepted: %q", value)
			}
			if strings.Contains(value, "{{") || strings.Contains(value, "}}") {
				if _, err := doc.Apply(translationOutput(items)); err == nil {
					t.Fatalf("injected native action accepted: %q", value)
				}
			}
		}
	}
	source := `<img alt='Hello {{printf "%s" .Name}}' src="original.png">`
	doc, _ := ExtractTranslation(source)
	items := doc.Texts()
	items[0].Text = `Bonjour ' onerror='evil() <img src=x> &`
	got, err := doc.Apply(translationOutput(items))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `{{printf "%s" .Name}}`) || strings.Contains(got, `alt='Bonjour ' onerror=`) || strings.Contains(got, `<img src=x>`) {
		t.Fatal("attribute context escaped", got)
	}
	for _, bad := range []string{`<p>Hello {{printf "%s" .Name}</p>`, `<p>Hello {{printf "unterminated}}</p>`, `<p>Hello {{/* comment }}</p>`} {
		if _, err := ExtractTranslation(bad); err == nil {
			t.Fatal("malformed source native action accepted", bad)
		}
	}
}
