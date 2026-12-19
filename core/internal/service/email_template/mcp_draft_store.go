package email_template

import (
	"context"
	"fmt"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// Each MCP revision is an immutable template copy. Only our own metadata moves
// to the new copy: no campaign/API assignment writer has to share our locks.
// GoFrame passes this transaction context to the shared Create/GetTemplate
// functions, so new copies, revision metadata and audit commit atomically.
type MCPDraftStore struct{ DB gdb.DB }
type MCPDraftAfter func(context.Context, gdb.TX, MCPDraft) error

func revisionTemplateName(name string, id int, version int64) string {
	return fmt.Sprintf("%s [MCP draft %d v%d]", name, id, version)
}

func insertDraftRevision(tx gdb.TX, result MCPDraft, key, inputHash string) error {
	_, err := tx.Exec(`INSERT INTO okwhip_mcp_draft_revisions(draft_id,version,template_id,name,idempotency_key,input_hash,result_hash,created_at) VALUES (?,?,?,?,?,?,?,?)`, result.DraftID, result.Version, result.TemplateID, result.Name, key, inputHash, result.RevisionHash, time.Now().Unix())
	return err
}

func (s MCPDraftStore) Create(ctx context.Context, client string, input MCPDraftInput, after MCPDraftAfter) (MCPDraft, error) {
	if s.DB == nil || !validDraftClient(client) || !draftKey.MatchString(input.IdempotencyKey) || validateDraft(input.Name, input.HTML) != nil {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(2026120106)`); err != nil {
			return err
		}
		hash := draftCreateHash(input.Name, input.HTML)
		row, err := tx.GetOne(`SELECT id,input_hash FROM okwhip_mcp_drafts WHERE client_id=? AND idempotency_key=?`, client, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if !row.IsEmpty() {
			if row["input_hash"].String() != hash {
				return ErrDraftConflict
			}
			result, err = replayDraftRevision(ctx, tx, client, row["id"].Int(), input.IdempotencyKey, hash)
		} else {
			sequence, err := tx.GetOne(`SELECT nextval(pg_get_serial_sequence('okwhip_mcp_drafts','id')) AS draft_id`)
			if err != nil {
				return err
			}
			draftID := sequence["draft_id"].Int()
			if draftID <= 0 || draftID > 2147483647 {
				return ErrDraftConflict
			}
			templateName := revisionTemplateName(input.Name, draftID, 1)
			templateID, err := CreateTemplate(ctx, templateName, 0, input.HTML, "", "", "")
			if err != nil {
				return err
			}
			now := time.Now().Unix()
			if _, err = tx.Exec(`INSERT INTO okwhip_mcp_drafts(id,template_id,client_id,idempotency_key,input_hash,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`, draftID, templateID, client, input.IdempotencyKey, hash, now, now); err != nil {
				return err
			}
			result = draftResult(draftID, templateID, 1, input.Name, templateName, input.HTML)
			if err = insertDraftRevision(tx, result, input.IdempotencyKey, hash); err != nil {
				return err
			}
			result.Created = true
		}
		if err != nil {
			return err
		}
		if after != nil {
			return after(ctx, tx, result)
		}
		return nil
	})
	return result, err
}

func (s MCPDraftStore) Get(ctx context.Context, client string, id int) (MCPDraft, error) {
	if s.DB == nil || !validDraftClient(client) || id <= 0 || id > 2147483647 {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) (err error) {
		result, err = draftSnapshot(ctx, tx, client, id, 0)
		return err
	})
	return result, err
}

func (s MCPDraftStore) Update(ctx context.Context, client string, input MCPDraftUpdate, after MCPDraftAfter) (MCPDraft, error) {
	if s.DB == nil || !validDraftClient(client) || input.DraftID <= 0 || input.DraftID > 2147483647 || input.ExpectedVersion <= 0 || input.ExpectedVersion >= 2147483647 || !draftHash.MatchString(input.ExpectedHash) || !draftKey.MatchString(input.IdempotencyKey) || validateDraft(input.Name, input.HTML) != nil {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		before, err := draftSnapshot(ctx, tx, client, input.DraftID, 0)
		if err != nil {
			return err
		}
		if err = retainDraftBaseline(tx, before); err != nil {
			return err
		}
		hash := draftUpdateHash(input)
		known, err := tx.GetOne(`SELECT version FROM okwhip_mcp_draft_revisions WHERE draft_id=? AND idempotency_key=?`, input.DraftID, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if !known.IsEmpty() {
			result, err = replayDraftRevision(ctx, tx, client, input.DraftID, input.IdempotencyKey, hash)
		} else {
			if before.Version != input.ExpectedVersion || before.RevisionHash != input.ExpectedHash {
				return ErrDraftConflict
			}
			version := before.Version + 1
			templateName := revisionTemplateName(input.Name, input.DraftID, version)
			templateID, err := CreateTemplate(ctx, templateName, 0, input.HTML, "", "", "")
			if err != nil {
				return err
			}
			result = draftResult(input.DraftID, templateID, version, input.Name, templateName, input.HTML)
			if err = insertDraftRevision(tx, result, input.IdempotencyKey, hash); err != nil {
				return err
			}
			if _, err = tx.Exec(`UPDATE okwhip_mcp_drafts SET template_id=?,version=?,updated_at=? WHERE id=? AND client_id=?`, templateID, version, time.Now().Unix(), input.DraftID, client); err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		if after != nil {
			return after(ctx, tx, result)
		}
		return nil
	})
	return result, err
}
