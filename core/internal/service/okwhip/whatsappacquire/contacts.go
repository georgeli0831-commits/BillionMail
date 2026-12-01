package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
)

// The company-owned import batch AND row must match before the pure extractor
// sees an import reference. Invalid entries remain unknown with raw provenance.
func extractContacts(record record) channelcontact.Result {
	detail := record.detail
	detail.Evidence = make([]sourcing.Evidence, 0, len(record.detail.Evidence))
	rejected := []channelcontact.Unknown{}
	for index, e := range record.detail.Evidence {
		if index >= channelcontact.MaxEvidence {
			break
		}
		linked := e.ImportBatchID == record.importBatchID && e.ImportRow == record.importRow
		if record.importReferences != nil {
			linked = record.importReferences[sourcing.ImportEvidenceReferenceKey(e.ID, e.ImportBatchID, e.ImportRow)]
		}
		if e.ImportBatchID > 0 && !linked {
			if e.Field == channelcontact.Phone || e.Field == channelcontact.WhatsAppURL {
				invalidDetail := detail
				invalidDetail.Evidence = []sourcing.Evidence{e}
				invalidDetail.ImportBatches = nil
				rejected = append(rejected, channelcontact.Extract(invalidDetail).Unknown...)
			}
			continue
		}
		detail.Evidence = append(detail.Evidence, e)
	}
	result := channelcontact.Extract(detail)
	result.Truncated = len(record.detail.Evidence) > channelcontact.MaxEvidence
	result.Unknown = append(result.Unknown, rejected...)
	return result
}
