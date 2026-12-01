package askai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGetHtmlRecoversEmptyOrMissingDraftWithoutReasoning(t *testing.T) {
	localAIFixture(t)
	final := "<!DoCtYpE html>\n<HTML lang=\"zh\"><head><title>İstanbul Kitchen 测试</title></head><body>最终草稿</body></HTML>"
	content := "Reasoning about İstanbul mentions <!DOCTYPE html> and an earlier draft.\n```html\n<!DOCTYPE html><html><body>Earlier</body></html>\n```\nMore reasoning.\n```HTML\n" + final + "\n```"
	for _, file := range []struct {
		name string
		data *string
	}{
		{name: "missing"},
		{name: "empty", data: new(string)},
		{name: "whitespace", data: stringPointer(" \n\t")},
	} {
		t.Run(file.name, func(t *testing.T) {
			id := "synthetic-html-" + file.name
			writeHTMLMessages(t, id, []Message{{Role: "user", Content: "synthetic prompt"}, {Role: "assistant", Content: content}})
			if file.data != nil {
				if err := os.WriteFile(filepath.Join(CHAT_CONFIG_PATH, id, "code.html"), []byte(*file.data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := GetHtml(id)
			if err != nil || got != final {
				t.Fatalf("expected final complete HTML without reasoning; got %q, error %v", got, err)
			}
		})
	}
}

func TestGetHtmlPreservesSavedManualDraft(t *testing.T) {
	localAIFixture(t)
	id := "synthetic-manual-html"
	writeHTMLMessages(t, id, []Message{{Role: "assistant", Content: "<!DOCTYPE html><html><body>Generated</body></html>"}})
	manual := "<section>人工修改的模板片段</section>\n"
	if err := os.WriteFile(filepath.Join(CHAT_CONFIG_PATH, id, "code.html"), []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := GetHtml(id)
	if err != nil || got != manual {
		t.Fatalf("manual draft was replaced: %q, %v", got, err)
	}
}

func TestGetHtmlRejectsIncompleteOrUserOnlyHTML(t *testing.T) {
	localAIFixture(t)
	complete := "<!DOCTYPE html><html><body>Older</body></html>"
	for _, messages := range [][]Message{
		{{Role: "user", Content: complete}},
		{{Role: "assistant", Content: "<!DOCTYPE html><html><body>unfinished"}},
		{{Role: "assistant", Content: complete}, {Role: "user", Content: "new request"}, {Role: "assistant", Content: "No complete document"}},
		{{Role: "assistant", Content: complete + "\nFinal revision: <html><body>unfinished"}},
	} {
		id := "synthetic-incomplete-html"
		writeHTMLMessages(t, id, messages)
		got, err := GetHtml(id)
		if err != nil || got != "" {
			t.Fatalf("incomplete or user-only HTML accepted: %q, %v", got, err)
		}
	}
}

func TestGetHtmlRecoversAssistantHTMLField(t *testing.T) {
	localAIFixture(t)
	id := "synthetic-html-field"
	want := "<html><body>已提取的完整模板</body></html>"
	writeHTMLMessages(t, id, []Message{{Role: "assistant", HtmlContent: want, Content: "Here is the draft."}, {Role: "user", Content: "View draft"}})
	got, err := GetHtml(id)
	if err != nil || got != want {
		t.Fatalf("assistant HTML field not recovered: %q, %v", got, err)
	}
}

func writeHTMLMessages(t *testing.T, id string, messages []Message) {
	t.Helper()
	dir := filepath.Join(CHAT_CONFIG_PATH, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "message.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func stringPointer(value string) *string { return &value }
