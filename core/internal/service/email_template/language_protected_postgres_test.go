package email_template

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestLanguagePostgresProtectedLiteralsDoNotReachProseTranslator(t *testing.T) {
	db := languageFixture(t)
	ctx := context.Background()
	calls, sawLiteral := 0, false
	model := func(_ context.Context, _, _, _, raw string) (string, error) {
		calls++
		var input struct {
			Texts []TranslationText `json:"texts"`
		}
		if err := json.Unmarshal([]byte(raw), &input); err != nil {
			return "", err
		}
		for i := range input.Texts {
			sawLiteral = sawLiteral || strings.Contains(input.Texts[i].Text, "21+")
			input.Texts[i].Text = strings.ReplaceAll(strings.ReplaceAll(input.Texts[i].Text, "Hello", "Bonjour"), "21+", "18+")
		}
		return translationOutput(input.Texts), nil
	}
	input := languageRequest("protected_mask_success_01")
	job, err := translateLanguage(ctx, db, input, model)
	if err != nil || job == nil || job.State != "completed" || sawLiteral || calls != 1 {
		t.Fatal("prose translation must not see or change original protected literal", job, err, sawLiteral, calls)
	}
	copy, err := db.GetOne(ctx, `SELECT content FROM email_templates WHERE id=?`, job.ResultTemplateID)
	if err != nil || copy["content"].String() != `<p>Bonjour 21+ {{name}}</p>` {
		t.Fatal("literal was not restored exactly", err)
	}
	replay, err := translateLanguage(ctx, db, input, model)
	if err != nil || replay.ResultTemplateID != job.ResultTemplateID || calls != 1 {
		t.Fatal("idempotent read repeated model", err)
	}
	countTemplates(t, db, 2)
}

func TestLanguagePostgresProtectedTokenFailuresNeverSaveOrRetry(t *testing.T) {
	for _, kind := range []string{"lost", "duplicate", "foreign", "cross_id", "new_fact", "reserved_source", "source_expansion"} {
		t.Run(kind, func(t *testing.T) {
			db := languageFixture(t)
			ctx := context.Background()
			source := `<p>Hello 21+</p><p>Contact 580 g {{name}}</p>`
			if kind == "reserved_source" {
				source = `<p>Hello __OKWHIP_LITERAL_reserved 21+</p>`
			}
			if kind == "source_expansion" {
				source = "<p>Hello " + strings.Repeat("1 x ", 1000) + "</p>"
			}
			if _, err := db.Exec(ctx, `UPDATE email_templates SET content=? WHERE id=1`, source); err != nil {
				t.Fatal(err)
			}
			before, err := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=1`)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, _ := json.Marshal(before)
			calls := 0
			model := func(_ context.Context, _, _, _, payload string) (string, error) {
				calls++
				var input struct {
					Texts []TranslationText `json:"texts"`
				}
				if err := json.Unmarshal([]byte(payload), &input); err != nil {
					return "", err
				}
				first := translationLiteralToken.FindString(input.Texts[0].Text)
				switch kind {
				case "lost":
					input.Texts[0].Text = strings.Replace(input.Texts[0].Text, first, "", 1)
				case "duplicate":
					input.Texts[0].Text += first
				case "foreign":
					input.Texts[0].Text = strings.Replace(input.Texts[0].Text, first, first[:len(first)-3]+"z__", 1)
				case "cross_id":
					second := translationLiteralToken.FindString(input.Texts[1].Text)
					input.Texts[0].Text = strings.Replace(input.Texts[0].Text, first, second, 1)
					input.Texts[1].Text = strings.Replace(input.Texts[1].Text, second, first, 1)
				case "new_fact":
					input.Texts[0].Text += " 42"
				}
				return translationOutput(input.Texts), nil
			}
			input := languageRequest("protected_token_failure_" + kind)
			job, err := translateLanguage(ctx, db, input, model)
			wantCalls := 1
			if kind == "reserved_source" || kind == "source_expansion" {
				wantCalls = 0
			}
			if err != nil || job == nil || job.State != "failed" || job.ResultTemplateID != 0 || job.ErrorCode != "invalid_translation" || calls != wantCalls {
				t.Fatal("bad token created a draft or wrong call count", job, err, calls)
			}
			if job.ValidationReason != "PROTECTED_COUNT" && job.ValidationReason != "PROTECTED_VALUE" && !(kind == "source_expansion" && job.ValidationReason == "OUTPUT_LIMIT") {
				t.Fatal("unbounded diagnostic", job.ValidationReason)
			}
			replay, err := translateLanguage(ctx, db, input, model)
			if err != nil || replay.ValidationReason != job.ValidationReason || calls != wantCalls {
				t.Fatal("failed request retried", err, calls)
			}
			countTemplates(t, db, 1)
			after, err := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=1`)
			if err != nil {
				t.Fatal(err)
			}
			unchanged, _ := json.Marshal(after)
			if string(unchanged) != string(snapshot) {
				t.Fatal("failed translation changed original row")
			}
			public, _ := json.Marshal(job)
			if strings.Contains(string(public), translationLiteralStem) || strings.Contains(string(public), "21+") {
				t.Fatal("literal or token escaped into public job")
			}
		})
	}
}
