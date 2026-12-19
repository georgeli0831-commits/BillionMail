package email_template

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSyntheticTranslationProbe(t *testing.T) {
	for _, failure := range []string{"", "service", "id", "lost", "unchanged", "extra"} {
		calls := 0
		generate := func(ctx context.Context, supplier, model, system, input string) (string, error) {
			calls++
			var request struct {
				Source string            `json:"source_language"`
				Target string            `json:"target_language"`
				Texts  []TranslationText `json:"texts"`
			}
			if supplier != "deepseek" || model != "example" || system != translationSystem ||
				json.Unmarshal([]byte(input), &request) != nil || request.Source != "en" || request.Target != "zh" || len(request.Texts) != 1 {
				t.Fatal("unexpected translation request")
			}
			row := request.Texts[0]
			token := translationLiteralToken.FindString(row.Text)
			if token == "" || strings.Contains(row.Text, "12") {
				t.Fatal("number not protected")
			}
			if failure == "service" {
				return "", errors.New("offline")
			}
			if failure != "unchanged" {
				row.Text = "我们有 " + token + " 箱样品。"
			}
			switch failure {
			case "id":
				row.ID = "unknown"
			case "lost":
				row.Text = "我们有 12 箱样品。"
			case "extra":
				row.Text += " 42"
			}
			body, _ := json.Marshal(map[string]any{"translations": []TranslationText{row}})
			return string(body), nil
		}
		if ok := probeTranslation(context.Background(), "example", generate); ok != (failure == "") || calls != 1 {
			t.Fatalf("probe %q ok=%v calls=%d", failure, ok, calls)
		}
	}
}
