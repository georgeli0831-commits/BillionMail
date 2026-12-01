// Package channelcontact normalizes explicit public contact evidence. It does
// not verify platform accounts, infer permission, access networks or mutate data.
package channelcontact

import "billionmail-core/internal/service/okwhip/channelcontact/syntax"
import "billionmail-core/internal/service/okwhip/sourcing"

const (
	Phone            = "phone"
	WhatsAppURL      = "whatsapp_url"
	SourceUnverified = "source_unverified"
	ConsentUnknown   = "consent_unknown"
	MaxEvidence      = 200
)

var ErrInvalidPhone = syntax.ErrInvalidPhone
var ErrInvalidWhatsAppURL = syntax.ErrInvalidWhatsAppURL

// WhatsAppLink identifies a published click-to-chat link, never an account or a
// platform user ID. A syntactically correct link may refer to an inactive number.
type WhatsAppLink = syntax.WhatsAppLink

type Provenance struct {
	ImportSources       []sourcing.ImportEvidenceSource `json:"import_sources,omitempty"`
	EvidenceID          int64                           `json:"evidence_id"`
	CompanyID           int64                           `json:"company_id"`
	Field               string                          `json:"field"`
	RawValue            string                          `json:"raw_value"`
	SourceURL           string                          `json:"source_url"`
	Quote               string                          `json:"quote"`
	RetrievedAt         int64                           `json:"retrieved_at"`
	CreatedAt           int64                           `json:"created_at"`
	ImportBatchID       int64                           `json:"import_batch_id"`
	ImportRow           int                             `json:"import_row"`
	ImportSourceKind    string                          `json:"import_source_kind"`
	ImportSourceName    string                          `json:"import_source_name"`
	ImportFileName      string                          `json:"import_file_name"`
	ImportPayloadSHA256 string                          `json:"import_payload_sha256"`
}

type Contact struct {
	Kind             string       `json:"kind"`
	Canonical        string       `json:"canonical"`
	PhoneE164        string       `json:"phone_e164"`
	WhatsAppURL      string       `json:"whatsapp_url"`
	SourceStatus     string       `json:"source_status"`
	ConsentStatus    string       `json:"consent_status"`
	PlatformVerified bool         `json:"platform_verified"`
	Provenance       []Provenance `json:"provenance"`
}

// Unknown is excluded from Contacts and cannot satisfy a future contact filter.
type Unknown struct {
	Reason           string     `json:"reason"`
	SourceStatus     string     `json:"source_status"`
	ConsentStatus    string     `json:"consent_status"`
	PlatformVerified bool       `json:"platform_verified"`
	Provenance       Provenance `json:"provenance"`
}

type Result struct {
	Contacts  []Contact `json:"contacts"`
	Unknown   []Unknown `json:"unknown"`
	Truncated bool      `json:"truncated"`
}
