package email_template

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MCPDraftHTMLLimit = 32 * 1024

var (
	ErrDraftInvalid  = errors.New("invalid draft request")
	ErrDraftMissing  = errors.New("draft not accessible")
	ErrDraftConflict = errors.New("draft revision conflict")
	draftKey         = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
	draftHash        = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type MCPDraftInput struct {
	Name           string `json:"name"`
	HTML           string `json:"html"`
	IdempotencyKey string `json:"idempotency_key"`
}
type MCPDraftUpdate struct {
	TemplateID      int    `json:"template_id"`
	ExpectedVersion int64  `json:"expected_version"`
	ExpectedHash    string `json:"expected_hash"`
	Name            string `json:"name"`
	HTML            string `json:"html"`
}
type MCPDraft struct {
	TemplateID      int    `json:"template_id"`
	Name            string `json:"name"`
	HTML            string `json:"html"`
	Version         int64  `json:"version"`
	RevisionHash    string `json:"revision_hash"`
	HTMLSHA256      string `json:"html_sha256"`
	Created         bool   `json:"created"`
	DeliveryEnabled bool   `json:"delivery_enabled"`
}

func MCPDraftSchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_mcp_drafts(id BIGSERIAL PRIMARY KEY,template_id INT NOT NULL UNIQUE,client_id VARCHAR(32) NOT NULL,idempotency_key VARCHAR(128) NOT NULL,input_hash CHAR(64) NOT NULL,version BIGINT NOT NULL DEFAULT 1 CHECK(version>0),created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(client_id,idempotency_key))`}
}

func draftDigest(value []byte) string { h := sha256.Sum256(value); return hex.EncodeToString(h[:]) }
func draftRevision(name, html string) string {
	raw, _ := json.Marshal([]string{name, html})
	return draftDigest(raw)
}
func validDraftClient(client string) bool {
	return client == "codex-drafts" || client == "claude-drafts"
}
func validateDraft(name, html string) error {
	if !utf8.ValidString(name) || !utf8.ValidString(html) || strings.TrimSpace(name) == "" || len(name) > 160 || strings.TrimSpace(html) == "" || len(html) > MCPDraftHTMLLimit || strings.ContainsAny(name, "\x00\r\n") || strings.ContainsRune(html, '\x00') {
		return ErrDraftInvalid
	}
	return nil
}
