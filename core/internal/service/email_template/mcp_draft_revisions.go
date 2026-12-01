package email_template

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

func draftResult(draftID, templateID int, version int64, name, templateName, html string) MCPDraft {
	return MCPDraft{DraftID: draftID, TemplateID: templateID, Name: name, TemplateName: templateName, HTML: html, Version: version, RevisionHash: draftRevision(name, templateName, html), HTMLSHA256: draftDigest([]byte(html))}
}

// A caller supplies a stable client-owned draft ID, never an arbitrary native
// template ID. Metadata is locked before any revision/template is selected.
func draftSnapshot(ctx context.Context, tx gdb.TX, client string, draftID int, version int64) (MCPDraft, error) {
	meta, err := tx.GetOne(`SELECT template_id,version FROM okwhip_mcp_drafts WHERE id=? AND client_id=? FOR UPDATE`, draftID, client)
	if err != nil {
		return MCPDraft{}, err
	}
	if meta.IsEmpty() {
		return MCPDraft{}, ErrDraftMissing
	}
	if version == 0 {
		version = meta["version"].Int64()
	}
	revision, err := tx.GetOne(`SELECT template_id,name FROM okwhip_mcp_draft_revisions WHERE draft_id=? AND version=?`, draftID, version)
	if err != nil {
		return MCPDraft{}, err
	}
	templateID := meta["template_id"].Int()
	if revision.IsEmpty() && version != meta["version"].Int64() {
		return MCPDraft{}, ErrDraftMissing
	}
	if !revision.IsEmpty() {
		templateID = revision["template_id"].Int()
	}
	// This serializes UI edits while reading the source, but assignment writers
	// need no lock: MCP never writes this template again, even on update.
	row, err := tx.GetOne(`SELECT id FROM email_templates WHERE id=? FOR UPDATE`, templateID)
	if err != nil {
		return MCPDraft{}, err
	}
	if row.IsEmpty() {
		return MCPDraft{}, ErrDraftMissing
	}
	template, err := GetTemplate(ctx, templateID)
	if err != nil {
		return MCPDraft{}, err
	}
	if template == nil {
		return MCPDraft{}, ErrDraftMissing
	}
	name := revision["name"].String()
	if revision.IsEmpty() {
		name = template.TempName
	}
	if template.AddType != 0 || template.Chat_id != "" || len(template.TempName) > 255 || validateDraft(name, template.Content) != nil {
		return MCPDraft{}, ErrDraftConflict
	}
	return draftResult(draftID, templateID, version, name, template.TempName, template.Content), nil
}

func replayDraftRevision(ctx context.Context, tx gdb.TX, client string, draftID int, key, inputHash string) (MCPDraft, error) {
	revision, err := tx.GetOne(`SELECT version,input_hash,result_hash FROM okwhip_mcp_draft_revisions WHERE draft_id=? AND idempotency_key=?`, draftID, key)
	if err != nil {
		return MCPDraft{}, err
	}
	if revision.IsEmpty() {
		return draftSnapshot(ctx, tx, client, draftID, 0)
	}
	if revision["input_hash"].String() != inputHash {
		return MCPDraft{}, ErrDraftConflict
	}
	result, err := draftSnapshot(ctx, tx, client, draftID, revision["version"].Int64())
	if err != nil {
		return MCPDraft{}, err
	}
	// An owner UI edit must not turn a retry into a different saved result.
	if result.RevisionHash != revision["result_hash"].String() {
		return MCPDraft{}, ErrDraftConflict
	}
	return result, nil
}

func retainDraftBaseline(tx gdb.TX, result MCPDraft) error {
	row, err := tx.GetOne(`SELECT id FROM okwhip_mcp_draft_revisions WHERE draft_id=? AND version=?`, result.DraftID, result.Version)
	if err != nil || !row.IsEmpty() {
		return err
	}
	meta, err := tx.GetOne(`SELECT idempotency_key,input_hash FROM okwhip_mcp_drafts WHERE id=?`, result.DraftID)
	if err != nil {
		return err
	}
	return insertDraftRevision(tx, result, meta["idempotency_key"].String(), meta["input_hash"].String())
}
