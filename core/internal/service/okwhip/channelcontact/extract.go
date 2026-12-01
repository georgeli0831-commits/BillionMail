package channelcontact

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"reflect"
	"sort"
	"strings"
)

func provenance(e sourcing.Evidence) Provenance {
	return Provenance{EvidenceID: e.ID, CompanyID: e.CompanyID, Field: e.Field, RawValue: e.Value, SourceURL: e.SourceURL, Quote: e.Excerpt, ImportSources: e.ImportSources, RetrievedAt: e.RetrievedAt, CreatedAt: e.CreatedAt, ImportBatchID: e.ImportBatchID, ImportRow: e.ImportRow}
}

func batchReference(detail sourcing.CompanyDetail, e sourcing.Evidence) (sourcing.ImportBatch, bool) {
	if e.ImportBatchID <= 0 || e.ImportRow < 2 {
		return sourcing.ImportBatch{}, false
	}
	for index, batch := range detail.ImportBatches {
		if index >= MaxEvidence {
			break
		}
		if batch.ID == e.ImportBatchID && batch.StrategyID == detail.Company.StrategyID && batch.RowCount >= 1 && batch.RowCount <= 1000 && e.ImportRow <= batch.RowCount+1 {
			return batch, true
		}
	}
	return sourcing.ImportBatch{}, false
}

func source(detail sourcing.CompanyDetail, e sourcing.Evidence, p *Provenance) string {
	if e.ImportReferenceInvalid {
		return "invalid_import_reference"
	}
	if e.ImportBatchID < 0 || e.ImportRow < 0 || e.ImportBatchID == 0 && e.ImportRow != 0 {
		return "invalid_import_reference"
	}
	batch, batchOK := batchReference(detail, e)
	if e.ImportBatchID > 0 && !batchOK {
		return "invalid_import_reference"
	}
	if e.SourceURL != "" && !sourceURL(e.SourceURL) {
		return "invalid_source_url"
	}
	if e.SourceURL == "" && !batchOK {
		return "missing_source"
	}
	if !batchOK {
		if e.RetrievedAt <= 0 {
			return "missing_retrieved_at"
		}
		if strings.TrimSpace(e.Excerpt) == "" {
			return "missing_quote"
		}
		if !strings.Contains(e.Excerpt, e.Value) {
			return "invalid_quote"
		}
	}
	if batchOK {
		p.ImportSourceKind, p.ImportSourceName, p.ImportFileName, p.ImportPayloadSHA256 = batch.SourceKind, batch.SourceName, batch.FileName, batch.CanonicalPayloadSHA256
	}
	return ""
}

// Extract accepts a server-owned detail, not an authorization assertion or an
// arbitrary browser DTO. Unknown/inferred values never satisfy a contact filter.
func Extract(detail sourcing.CompanyDetail) Result {
	result := Result{Contacts: []Contact{}, Unknown: []Unknown{}, Truncated: len(detail.Evidence) > MaxEvidence}
	indices := map[string]int{}
	for index, e := range detail.Evidence {
		if index >= MaxEvidence {
			break
		}
		if e.Field != Phone && e.Field != WhatsAppURL {
			continue
		}
		p := provenance(e)
		reason := ""
		switch {
		case detail.Company.ID <= 0 || detail.Company.StrategyID <= 0 || e.CompanyID != detail.Company.ID || e.ID <= 0:
			reason = "invalid_evidence_reference"
		case e.Label != "fact":
			reason = "not_fact"
		default:
			reason = source(detail, e, &p)
		}
		contact := Contact{Kind: e.Field, SourceStatus: SourceUnverified, ConsentStatus: ConsentUnknown, PlatformVerified: false, Provenance: []Provenance{p}}
		if reason == "" {
			if e.Field == Phone {
				phone, err := NormalizePhone(e.Value)
				if err != nil {
					reason = "invalid_phone"
				} else {
					contact.Canonical, contact.PhoneE164 = phone, phone
				}
			} else {
				link, err := ParseWhatsAppURL(e.Value)
				if err != nil {
					reason = "invalid_whatsapp_url"
				} else {
					contact.Canonical, contact.PhoneE164, contact.WhatsAppURL = link.Canonical, link.PhoneE164, link.Canonical
				}
			}
		}
		if reason != "" {
			result.Unknown = append(result.Unknown, Unknown{Reason: reason, SourceStatus: SourceUnverified, ConsentStatus: ConsentUnknown, PlatformVerified: false, Provenance: p})
			continue
		}
		key := contact.Kind + ":" + contact.Canonical
		if position, ok := indices[key]; ok {
			duplicate := false
			for _, prior := range result.Contacts[position].Provenance {
				if prior.EvidenceID == p.EvidenceID && reflect.DeepEqual(prior, p) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				result.Contacts[position].Provenance = append(result.Contacts[position].Provenance, p)
			}
		} else {
			indices[key] = len(result.Contacts)
			result.Contacts = append(result.Contacts, contact)
		}
	}
	sort.Slice(result.Contacts, func(i, j int) bool {
		if result.Contacts[i].Kind != result.Contacts[j].Kind {
			return result.Contacts[i].Kind < result.Contacts[j].Kind
		}
		return result.Contacts[i].Canonical < result.Contacts[j].Canonical
	})
	return result
}
