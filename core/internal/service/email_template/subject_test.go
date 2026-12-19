package email_template

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestNormalizeTemplateSubject(t *testing.T) {
	for _, value := range []string{"Subject\r\nBcc: any@example.invalid", strings.Repeat("字", 221)} {
		if _, err := normalizeSubject(value); !errors.Is(err, ErrInvalidSubject) {
			t.Fatalf("unexpected validation error: %v", err)
		}
	}
	maxSubject := strings.Repeat("字", 220)
	if got, err := normalizeSubject(" " + maxSubject + " "); err != nil || got != maxSubject {
		t.Fatalf("valid Unicode subject rejected: %v", err)
	}
}

func TestTemplateSubjectPostgresPreservesOmittedAndAllowsClearing(t *testing.T) {
	ctx := context.Background()
	db := languageFixture(t)
	if _, err := db.Exec(ctx, `ALTER TABLE email_templates ADD COLUMN IF NOT EXISTS subject TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	previous := gdb.GetConfig("default")
	if err := gdb.SetConfigGroup("default", gdb.ConfigGroup{*db.GetConfig()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.SetConfigGroup("default", previous) })

	old, err := GetTemplate(ctx, 1)
	if err != nil || old == nil || old.Subject != "" {
		t.Fatalf("legacy template subject was not optional: %v", err)
	}
	id, err := CreateTemplate(ctx, "Subject fixture", 0, "<p>HTML</p>", "", "", "  真实邮件主题  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateTemplate(ctx, id, "Renamed fixture", "", "", nil); err != nil {
		t.Fatal(err)
	}
	list, err := GetTemplatesAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list {
		if item.Id == id && item.TempName == "Renamed fixture" && item.Subject == "真实邮件主题" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("renamed template and subject were not returned by the compose list")
	}

	empty := ""
	if err := UpdateTemplate(ctx, id, "", "", "", &empty); err != nil {
		t.Fatal(err)
	}
	item, err := GetTemplate(ctx, id)
	if err != nil || item == nil || item.Subject != "" || item.Content != "<p>HTML</p>" {
		t.Fatalf("clearing the subject changed other template data: %v", err)
	}
}
