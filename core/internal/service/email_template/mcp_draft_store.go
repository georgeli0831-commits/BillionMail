package email_template

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// MCPDraftStore adds ownership/revisions around the shared template service.
// It has no delivery, provider, contact or filesystem dependencies. GoFrame's
// transaction context is passed to Create/Get/UpdateTemplate so their existing
// business writes and the MCP audit callback commit or roll back together.
type MCPDraftStore struct{ DB gdb.DB }
type MCPDraftAfter func(context.Context, gdb.TX, MCPDraft) error

func draftSnapshot(ctx context.Context, tx gdb.TX, client string, id int, lock bool) (MCPDraft, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	meta, err := tx.GetOne(`SELECT version FROM okwhip_mcp_drafts WHERE template_id=? AND client_id=?`+suffix, id, client)
	if err != nil {
		return MCPDraft{}, err
	}
	if meta.IsEmpty() {
		return MCPDraft{}, ErrDraftMissing
	}
	// Row locks also serialize the original UI's normal UPDATE/DELETE path.
	row, err := tx.GetOne(`SELECT id FROM email_templates WHERE id=?`+suffix, id)
	if err != nil {
		return MCPDraft{}, err
	}
	if row.IsEmpty() {
		return MCPDraft{}, ErrDraftMissing
	}
	template, err := GetTemplate(ctx, id)
	if err != nil {
		return MCPDraft{}, err
	}
	if template == nil {
		return MCPDraft{}, ErrDraftMissing
	}
	if template.AddType != 0 || template.Chat_id != "" {
		return MCPDraft{}, ErrDraftConflict
	}
	if validateDraft(template.TempName, template.Content) != nil {
		return MCPDraft{}, ErrDraftConflict
	}
	return MCPDraft{TemplateID: id, Name: template.TempName, HTML: template.Content, Version: meta["version"].Int64(), RevisionHash: draftRevision(template.TempName, template.Content), HTMLSHA256: draftDigest([]byte(template.Content))}, nil
}

func (s MCPDraftStore) Create(ctx context.Context, client string, input MCPDraftInput, after MCPDraftAfter) (MCPDraft, error) {
	if s.DB == nil || !validDraftClient(client) || !draftKey.MatchString(input.IdempotencyKey) || validateDraft(input.Name, input.HTML) != nil {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// Creation is rare; one transaction lock closes the duplicate-key race
		// without saving HTML in the idempotency metadata or audit record.
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(2026120106)`); err != nil {
			return err
		}
		hash := draftRevision(input.Name, input.HTML)
		row, err := tx.GetOne(`SELECT template_id,input_hash FROM okwhip_mcp_drafts WHERE client_id=? AND idempotency_key=?`, client, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if !row.IsEmpty() {
			if row["input_hash"].String() != hash {
				return ErrDraftConflict
			}
			result, err = draftSnapshot(ctx, tx, client, row["template_id"].Int(), true)
		} else {
			id, createErr := CreateTemplate(ctx, input.Name, 0, input.HTML, "", "")
			if createErr != nil {
				return createErr
			}
			now := time.Now().Unix()
			if _, err = tx.Exec(`INSERT INTO okwhip_mcp_drafts(template_id,client_id,idempotency_key,input_hash,created_at,updated_at) VALUES (?,?,?,?,?,?)`, id, client, input.IdempotencyKey, hash, now, now); err != nil {
				return err
			}
			result, err = draftSnapshot(ctx, tx, client, id, true)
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
	if s.DB == nil || !validDraftClient(client) || id <= 0 {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) (err error) {
		result, err = draftSnapshot(ctx, tx, client, id, true)
		return err
	})
	return result, err
}

func (s MCPDraftStore) Update(ctx context.Context, client string, input MCPDraftUpdate, after MCPDraftAfter) (MCPDraft, error) {
	if s.DB == nil || !validDraftClient(client) || input.TemplateID <= 0 || input.ExpectedVersion <= 0 || !draftHash.MatchString(input.ExpectedHash) || validateDraft(input.Name, input.HTML) != nil {
		return MCPDraft{}, ErrDraftInvalid
	}
	var result MCPDraft
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		before, err := draftSnapshot(ctx, tx, client, input.TemplateID, true)
		if err != nil {
			return err
		}
		if before.Version != input.ExpectedVersion || before.RevisionHash != input.ExpectedHash {
			return ErrDraftConflict
		}
		// Once assigned to a campaign or sending API this is no longer an
		// authoring-only draft. The owner can make a fresh draft instead.
		used, err := tx.GetOne(`SELECT 1 FROM email_tasks WHERE template_id=? UNION ALL SELECT 1 FROM api_templates WHERE template_id=? LIMIT 1`, input.TemplateID, input.TemplateID)
		if err != nil {
			return err
		}
		if !used.IsEmpty() {
			return ErrDraftConflict
		}
		if err = UpdateTemplate(ctx, input.TemplateID, input.Name, input.HTML, ""); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE okwhip_mcp_drafts SET version=version+1,updated_at=? WHERE template_id=? AND client_id=?`, time.Now().Unix(), input.TemplateID, client); err != nil {
			return err
		}
		result, err = draftSnapshot(ctx, tx, client, input.TemplateID, false)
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
