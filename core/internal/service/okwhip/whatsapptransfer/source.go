package whatsapptransfer

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
)

// Use the supplied TX directly, never a nested Store's short-lived context.
func selectedTx(ctx context.Context, tx gdb.TX, in Input) (channelcontact.Contact, error) {
	var zero channelcontact.Contact
	if err := suppression.AcquireTx(ctx, tx); err != nil {
		return zero, err
	}
	row, err := tx.GetOne(`SELECT c.*,EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE p.kind='domain' AND c.domain<>'' AND (p.value=c.domain OR right(c.domain,length(p.value)+1)='.'||p.value)) AS suppressed FROM okwhip_sourcing_companies c WHERE c.id=? FOR SHARE OF c`, in.CompanyID)
	if err != nil {
		return zero, err
	}
	if row.IsEmpty() {
		return zero, sourcing.ErrNotFound
	}
	if row["version"].Int() != in.CompanyVersion {
		return zero, whatsapp.ErrConflict
	}
	if row["status"].String() == "excluded" || row["suppressed"].Bool() {
		return zero, whatsapp.ErrBlocked
	}
	c := sourcing.Company{ID: in.CompanyID, Version: in.CompanyVersion, StrategyID: row["strategy_id"].Int64()}
	detail := sourcing.CompanyDetail{Company: c, Evidence: []sourcing.Evidence{}, ImportBatches: []sourcing.ImportBatch{}}
	rows, err := tx.GetAll(`SELECT * FROM okwhip_sourcing_evidence WHERE company_id=? ORDER BY id DESC LIMIT 201`, in.CompanyID)
	if err != nil {
		return zero, err
	}
	for _, r := range rows {
		e := sourcing.Evidence{ID: r["id"].Int64(), CompanyID: in.CompanyID, CreatedAt: r["created_at"].Int64(), UpdatedAt: r["updated_at"].Int64()}
		if json.Unmarshal(r["data"].Bytes(), &e.EvidenceInput) != nil {
			return zero, whatsapp.ErrUnavailable
		}
		detail.Evidence = append(detail.Evidence, e)
	}
	batches, valid, err := sourcing.ImportReferencesTx(tx, in.CompanyID, detail.Evidence)
	if err != nil {
		return zero, err
	}
	detail.ImportBatches = batches
	for i := range detail.Evidence {
		e := &detail.Evidence[i]
		if e.ImportBatchID > 0 && !valid[sourcing.ImportEvidenceReferenceKey(e.ID, e.ImportBatchID, e.ImportRow)] {
			e.ImportRow = 0
		}
	}

	for _, contact := range channelcontact.Extract(detail).Contacts {
		if contact.Kind == in.ContactKind && contact.Canonical == in.Canonical {
			return contact, nil
		}
	}
	return zero, whatsapp.ErrInvalid
}
