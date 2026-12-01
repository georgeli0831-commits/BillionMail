package agenthttp

import (
	"billionmail-core/internal/service/email_template"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func directDraft(t *testing.T, f *httpFixture) (email_template.MCPDraftStore, email_template.MCPDraft) {
	t.Helper()
	store := email_template.MCPDraftStore{DB: f.db}
	created, err := store.Create(context.Background(), "codex-drafts", email_template.MCPDraftInput{Name: "Synthetic immutable", HTML: "<p>Old immutable content</p>", IdempotencyKey: "immutable-create-key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return store, created
}

func revisionUpdate(created email_template.MCPDraft, key string) email_template.MCPDraftUpdate {
	return email_template.MCPDraftUpdate{DraftID: created.DraftID, ExpectedVersion: created.Version, ExpectedHash: created.RevisionHash, Name: created.Name, HTML: "<p>New independent content</p>", IdempotencyKey: key}
}

// Regression for the independently reproduced assignment race: while the MCP
// transaction is paused before commit, an unrelated owner connection reads and
// associates the previous native template. That association must keep its HTML.
func TestDraftConcurrentAssignmentKeepsOriginalTemplate(t *testing.T) {
	f := draftFixture(t)
	store, created := directDraft(t, f)
	ctx := context.Background()
	updated, err := store.Update(ctx, "codex-drafts", revisionUpdate(created, "concurrent-update-key"), func(_ context.Context, _ gdb.TX, result email_template.MCPDraft) error {
		if result.TemplateID == created.TemplateID || result.DraftID != created.DraftID {
			return errors.New("copy identity not distinct")
		}
		ownerCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		row, err := f.db.GetOne(ownerCtx, `SELECT content FROM email_templates WHERE id=?`, created.TemplateID)
		if err != nil {
			return err
		}
		if row["content"].String() != created.HTML {
			return errors.New("owner observed changed source before commit")
		}
		_, err = f.db.Exec(ownerCtx, `UPDATE email_tasks SET template_id=? WHERE id=7`, created.TemplateID)
		if err != nil {
			return err
		}
		_, err = f.db.Exec(ownerCtx, `INSERT INTO api_templates(id,create_time,template_id) VALUES (8,0,?)`, created.TemplateID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := f.db.GetOne(ctx, `SELECT t.content FROM email_tasks e JOIN email_templates t ON t.id=e.template_id WHERE e.id=7`)
	if err != nil || row["content"].String() != created.HTML {
		t.Fatal("campaign content changed after MCP commit", err)
	}
	row, err = f.db.GetOne(ctx, `SELECT t.content FROM api_templates e JOIN email_templates t ON t.id=e.template_id WHERE e.id=8`)
	if err != nil || row["content"].String() != created.HTML {
		t.Fatal("sending API content changed", err)
	}
	if updated.TemplateID == created.TemplateID || updated.HTML == created.HTML || f.count(t, `SELECT COUNT(*) FROM email_templates`) != 2 {
		t.Fatal("new revision not independent")
	}
}

func TestDraftUpdateReplayAndAuditRollbackKeepNoOrphans(t *testing.T) {
	f := draftFixture(t)
	store, created := directDraft(t, f)
	input := revisionUpdate(created, "immutable-update-key")
	second, err := store.Update(context.Background(), "codex-drafts", input, nil)
	if err != nil {
		t.Fatal(err)
	}
	third, err := store.Update(context.Background(), "codex-drafts", revisionUpdate(second, "immutable-third-key"), nil)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := store.Update(context.Background(), "codex-drafts", input, nil)
	if err != nil || replayed.TemplateID != second.TemplateID || replayed.Version != second.Version {
		t.Fatal("retry created or returned another version", replayed, err)
	}
	if f.count(t, `SELECT COUNT(*) FROM email_templates`) != 3 {
		t.Fatal("retry left another copy")
	}
	creation, err := store.Create(context.Background(), "codex-drafts", email_template.MCPDraftInput{Name: "Synthetic immutable", HTML: "<p>Old immutable content</p>", IdempotencyKey: "immutable-create-key"}, nil)
	if err != nil || creation.DraftID != created.DraftID || creation.TemplateID != created.TemplateID || creation.Version != 1 {
		t.Fatal("creation replay lost original revision", creation, err)
	}
	failure := errors.New("synthetic revision audit failure")
	_, err = store.Update(context.Background(), "codex-drafts", revisionUpdate(third, "rollback-update-key"), func(context.Context, gdb.TX, email_template.MCPDraft) error { return failure })
	if !errors.Is(err, failure) || f.count(t, `SELECT COUNT(*) FROM email_templates`) != 3 || f.count(t, `SELECT COUNT(*) FROM okwhip_mcp_draft_revisions`) != 3 {
		t.Fatal("audit failure orphaned revision", err)
	}
	latest, err := store.Get(context.Background(), "codex-drafts", created.DraftID)
	if err != nil || latest.TemplateID != third.TemplateID || latest.Version != third.Version {
		t.Fatal("rollback moved current revision", latest, err)
	}
	input.HTML = "<p>Changed under same key</p>"
	if _, err = store.Update(context.Background(), "codex-drafts", input, nil); !errors.Is(err, email_template.ErrDraftConflict) {
		t.Fatal("changed retry accepted", err)
	}
}

func TestDraftBaselineMigrationPreservesExistingRows(t *testing.T) {
	f := draftFixture(t)
	f.exec(t, `INSERT INTO email_templates(id,temp_name,add_type,content,render,chat_id,create_time,update_time) VALUES (50,'Earlier draft',0,'<p>Earlier version</p>','','',1,1)`)
	f.exec(t, `INSERT INTO okwhip_mcp_drafts(id,template_id,client_id,idempotency_key,input_hash,version,created_at,updated_at) VALUES (42,50,'codex-drafts','earlier-create-key',?,4,1,1)`, strings.Repeat("a", 64))
	store := email_template.MCPDraftStore{DB: f.db}
	before, err := store.Get(context.Background(), "codex-drafts", 42)
	if err != nil || before.TemplateID != 50 || before.Version != 4 {
		t.Fatal("existing draft inaccessible", before, err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_mcp_draft_revisions`) != 0 {
		t.Fatal("read performed migration writes")
	}
	copy, err := store.Update(context.Background(), "codex-drafts", revisionUpdate(before, "earlier-update-key"), nil)
	if err != nil || copy.DraftID != 42 || copy.TemplateID == 50 || copy.Version != 5 {
		t.Fatal("migration did not fork", copy, err)
	}
	row, err := f.db.GetOne(context.Background(), `SELECT content FROM email_templates WHERE id=50`)
	if err != nil || row["content"].String() != before.HTML || f.count(t, `SELECT COUNT(*) FROM okwhip_mcp_draft_revisions WHERE draft_id=42`) != 2 {
		t.Fatal("migration lost original", err)
	}
}

func TestDraftLogicalNamesDoNotCollideAcrossNativeCopies(t *testing.T) {
	f := draftFixture(t)
	store := email_template.MCPDraftStore{DB: f.db}
	name := strings.Repeat("字", 53) + "x"
	input := email_template.MCPDraftInput{Name: name, HTML: "<p>Names remain separate</p>", IdempotencyKey: "separate-name-key-1"}
	first, err := store.Create(context.Background(), "codex-drafts", input, nil)
	if err != nil {
		t.Fatal(err)
	}
	input.IdempotencyKey = "separate-name-key-2"
	second, err := store.Create(context.Background(), "codex-drafts", input, nil)
	if err != nil || first.DraftID == second.DraftID || first.TemplateName == second.TemplateName || first.Name != name || second.Name != name || len(first.TemplateName) > 255 {
		t.Fatal("native unique name or logical display changed", first.Name, second.Name, err)
	}
}
