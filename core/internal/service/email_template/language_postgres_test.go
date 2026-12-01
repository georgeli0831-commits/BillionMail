package email_template

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func languageFixture(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("EMAIL_LANGUAGE_TEST_POSTGRES") != "true" {
		t.Skip("requires the verified local synthetic PostgreSQL fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("language_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	if _, err = db.Exec(ctx, `CREATE TABLE email_templates(id SERIAL PRIMARY KEY,temp_name VARCHAR(255) UNIQUE,chat_id VARCHAR(255),add_type SMALLINT NOT NULL DEFAULT 0,content TEXT NOT NULL DEFAULT '',render TEXT NOT NULL DEFAULT '',create_time INTEGER NOT NULL DEFAULT 0,update_time INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO email_templates(temp_name,content,render,add_type) VALUES('Original','<p>Hello 21+ {{name}}</p>','{"module":"original"}',1)`); err != nil {
		t.Fatal(err)
	}
	return db
}
func languageRequest(key string) TranslateTemplateInput {
	return TranslateTemplateInput{TemplateID: 1, SourceLanguage: "en", TargetLanguage: "fr", Supplier: "saved-synthetic", Model: "saved-model", IdempotencyKey: key}
}
func fakeLanguageModel(_ context.Context, _, _, _, input string) (string, error) {
	var payload struct {
		Texts []TranslationText `json:"texts"`
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		return "", err
	}
	for i := range payload.Texts {
		payload.Texts[i].Text = strings.ReplaceAll(payload.Texts[i].Text, "Hello", "Bonjour")
	}
	return translationOutput(payload.Texts), nil
}
func countTemplates(t *testing.T, db gdb.DB, want int) {
	t.Helper()
	n, err := db.GetCount(context.Background(), `SELECT COUNT(*) FROM email_templates`)
	if err != nil || n != want {
		t.Fatalf("templates=%d want%d err=%v", n, want, err)
	}
}

func TestLanguagePostgresCopiesOriginalAndReplaysOneAttempt(t *testing.T) {
	db := languageFixture(t)
	ctx := context.Background()
	input := languageRequest("language_success_0001")
	calls := 0
	model := func(ctx context.Context, s, m, y, p string) (string, error) {
		calls++
		return fakeLanguageModel(ctx, s, m, y, p)
	}
	job, err := translateLanguage(ctx, db, input, model)
	if err != nil || job == nil || job.State != "completed" {
		t.Fatal(job, err)
	}
	countTemplates(t, db, 2)
	original, err := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=1`)
	if err != nil {
		t.Fatal(err)
	}
	if original["content"].String() != `<p>Hello 21+ {{name}}</p>` || original["render"].String() != `{"module":"original"}` || original["add_type"].Int() != 1 {
		t.Fatal("original changed", original)
	}
	copy, err := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=?`, job.ResultTemplateID)
	if err != nil || copy["content"].String() != `<p>Bonjour 21+ {{name}}</p>` || copy["add_type"].Int() != 0 {
		t.Fatal(copy, err)
	}
	replay, err := translateLanguage(ctx, db, input, model)
	if err != nil || replay.ResultTemplateID != job.ResultTemplateID || calls != 1 {
		t.Fatal("replay repeated provider", replay, err, calls)
	}
	input.TargetLanguage = "de"
	if _, err = translateLanguage(ctx, db, input, model); !errors.Is(err, ErrLanguageConflict) || calls != 1 {
		t.Fatal("key reuse accepted", err, calls)
	}
	input = languageRequest("language_child_00001")
	input.TemplateID = job.ResultTemplateID
	input.SourceLanguage = "fr"
	input.TargetLanguage = "es"
	child, err := translateLanguage(ctx, db, input, model)
	if err != nil || child.State != "completed" {
		t.Fatal(child, err)
	}
	versions, err := languageVersions(ctx, db, child.ResultTemplateID)
	if err != nil || len(versions) != 3 || versions[0].TemplateID != 1 || versions[2].ParentID != job.ResultTemplateID || versions[2].RootID != 1 {
		t.Fatal("language relation", versions, err)
	}
}

func TestLanguagePostgresFailureDoesNotCreatePartialCopy(t *testing.T) {
	for _, mode := range []string{"invalid_output", "provider_error", "source_changed", "transaction_rollback"} {
		t.Run(mode, func(t *testing.T) {
			db := languageFixture(t)
			ctx := context.Background()
			calls := 0
			if mode == "transaction_rollback" {
				if err := initializeLanguages(ctx, db); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(ctx, `ALTER TABLE okwhip_email_language_versions ADD CONSTRAINT reject_synthetic CHECK (template_id < 0)`); err != nil {
					t.Fatal(err)
				}
			}
			model := func(ctx context.Context, s, m, y, p string) (string, error) {
				calls++
				switch mode {
				case "invalid_output":
					return `{"translations":[]}`, nil
				case "provider_error":
					return "", errors.New("synthetic network failure")
				case "source_changed":
					if _, err := db.Exec(ctx, `UPDATE email_templates SET content='<p>New source 21+</p>' WHERE id=1`); err != nil {
						return "", err
					}
				}
				return fakeLanguageModel(ctx, s, m, y, p)
			}
			input := languageRequest("language_failure_0001")
			job, err := translateLanguage(ctx, db, input, model)
			if err != nil || job == nil || job.State != "failed" || job.ResultTemplateID != 0 {
				t.Fatal(job, err)
			}
			countTemplates(t, db, 1)
			if mode != "source_changed" {
				replay, err := translateLanguage(ctx, db, input, model)
				if err != nil || replay.State != "failed" || calls != 1 {
					t.Fatal("failed attempt retried provider", replay, err, calls)
				}
			}
		})
	}
}

func TestLanguagePostgresConcurrentSameKeyCallsModelOnce(t *testing.T) {
	db := languageFixture(t)
	ctx := context.Background()
	input := languageRequest("language_concurrent_01")
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	model := func(ctx context.Context, s, m, y, p string) (string, error) {
		calls.Add(1)
		close(started)
		<-release
		return fakeLanguageModel(ctx, s, m, y, p)
	}
	done := make(chan error, 1)
	go func() {
		job, err := translateLanguage(ctx, db, input, model)
		if err == nil && job.State != "completed" {
			err = errors.New("first attempt did not complete")
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("model not reached")
	}
	second, err := translateLanguage(ctx, db, input, model)
	close(release)
	if firstErr := <-done; firstErr != nil {
		t.Fatal(firstErr)
	}
	if err != nil || second.State != "started" || calls.Load() != 1 {
		t.Fatal("concurrent duplicate", second, err, calls.Load())
	}
	countTemplates(t, db, 2)
}

func TestLanguagePostgresDistinctKeysWithSharedPrefixCreateDistinctDrafts(t *testing.T) {
	db := languageFixture(t)
	for _, key := range []string{"email_translation_00001", "email_translation_00002"} {
		job, err := translateLanguage(context.Background(), db, languageRequest(key), fakeLanguageModel)
		if err != nil || job == nil || job.State != "completed" {
			t.Fatal(job, err)
		}
	}
	countTemplates(t, db, 3)
}

func TestLanguagePostgresClosedValidationReasonPersistsWithoutRawOutput(t *testing.T) {
	db := languageFixture(t)
	ctx := context.Background()
	calls := 0
	input := languageRequest("language_reason_00001")
	job, err := translateLanguage(ctx, db, input, func(ctx context.Context, supplier, model, system, payload string) (string, error) {
		calls++
		// With literal masking, tamper with one returned opaque value rather
		// than returning a raw number that would fail the earlier count gate.
		raw, err := fakeLanguageModel(ctx, supplier, model, system, payload)
		if err != nil {
			return "", err
		}
		token := translationLiteralToken.FindString(raw)
		return strings.Replace(raw, token, token[:len(token)-3]+"z__", 1), nil
	})
	if err != nil || job == nil || job.State != "failed" || job.ErrorCode != "invalid_translation" || job.ValidationReason != "PROTECTED_VALUE" || job.ResultTemplateID != 0 {
		t.Fatal("closed validation reason was not returned", job, err)
	}
	row, err := db.GetOne(ctx, `SELECT error_code FROM okwhip_email_translation_jobs WHERE key=?`, input.IdempotencyKey)
	if err != nil || row["error_code"].String() != "invalid_translation:PROTECTED_VALUE" {
		t.Fatal("reason storage did not use the closed existing column", err)
	}
	countTemplates(t, db, 1)
	replay, err := translateLanguage(ctx, db, input, func(context.Context, string, string, string, string) (string, error) {
		calls++
		return "", errors.New("must not run")
	})
	if err != nil || replay.ValidationReason != "PROTECTED_VALUE" || calls != 1 {
		t.Fatal("reading a failed attempt retried the model", err, calls)
	}
	if _, err = db.Exec(ctx, `UPDATE okwhip_email_translation_jobs SET error_code='invalid_translation' WHERE key=?`, input.IdempotencyKey); err != nil {
		t.Fatal(err)
	}
	legacy, err := readTranslationJob(ctx, db, input.IdempotencyKey)
	if err != nil || legacy.ErrorCode != "invalid_translation" || legacy.ValidationReason != "" {
		t.Fatal("legacy job no longer reads unchanged", err)
	}
}
