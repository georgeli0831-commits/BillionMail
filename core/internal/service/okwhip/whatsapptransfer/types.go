// Package whatsapptransfer records an explicit owner decision to create an
// unverified manual identity from a cited contact. It has no MCP tool or sender.
package whatsapptransfer

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type Input struct {
	CompanyID      int64  `json:"company_id"`
	CompanyVersion int    `json:"company_version"`
	ContactKind    string `json:"contact_kind"`
	Canonical      string `json:"canonical"`
	AccountRef     string `json:"account_ref"`
	UserID         string `json:"user_id"`
	DisplayName    string `json:"display_name"`
	Notes          string `json:"notes"`
}
type Result struct {
	Identity     whatsapp.Identity      `json:"identity"`
	RelatedID    int64                  `json:"related_id"`
	ReviewStatus string                 `json:"review_status"`
	Contact      channelcontact.Contact `json:"contact"`
}

func SchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_acquisition_transfers (
 id BIGSERIAL PRIMARY KEY, actor_id BIGINT NOT NULL, idempotency_key VARCHAR(128) NOT NULL,
 input_hash CHAR(64) NOT NULL, company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),
 company_version INTEGER NOT NULL, identity_id BIGINT NOT NULL REFERENCES okwhip_whatsapp_identities(id),
 review_status VARCHAR(32) NOT NULL DEFAULT 'pending_confirmation', contact JSONB NOT NULL,
 result JSONB NOT NULL, created_at BIGINT NOT NULL, UNIQUE(actor_id,idempotency_key),
 CHECK(review_status='pending_confirmation'))`}
}
