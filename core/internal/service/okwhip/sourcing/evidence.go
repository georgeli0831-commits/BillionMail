package sourcing

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func evidenceReferencesTx(tx gdb.TX, companyID int64, input EvidenceInput) error {
	if input.ImportBatchID > 0 {
		row, err := tx.GetOne(`SELECT i.row_count FROM okwhip_sourcing_imports i JOIN okwhip_sourcing_import_members m ON m.batch_id=i.id WHERE i.id=? AND m.company_id=? AND m.source_row=?`, input.ImportBatchID, companyID, input.ImportRow)
		if err != nil {
			return err
		}
		if row.IsEmpty() || input.ImportRow < 2 || input.ImportRow > row["row_count"].Int()+1 {
			return invalid("invalid import evidence reference")
		}
		linked, err := tx.GetOne(`SELECT e.id FROM okwhip_sourcing_import_evidence_sources l JOIN okwhip_sourcing_evidence e ON e.id=l.evidence_id AND e.company_id=l.company_id WHERE l.company_id=? AND l.batch_id=? AND l.source_row=? AND e.data - 'import_batch_id' - 'import_row'=CAST(? AS JSONB) LIMIT 1`, companyID, input.ImportBatchID, input.ImportRow, marshal(structSemanticWithoutAddress(importFactSemantic(input))))
		if err != nil {
			return err
		}
		if linked.IsEmpty() {
			return invalid("import fact must match its immutable source link")
		}
	}
	for _, id := range input.BasisEvidenceIDs {
		row, err := tx.GetOne(`SELECT id FROM okwhip_sourcing_evidence WHERE id=? AND company_id=?`, id, companyID)
		if err != nil {
			return err
		}
		if id <= 0 || row.IsEmpty() {
			return invalid("basis evidence must belong to this company")
		}
	}
	return nil
}

func insertEvidenceTx(tx gdb.TX, companyID int64, input EvidenceInput) error {
	input.BasisEvidenceIDs = emptySlice(input.BasisEvidenceIDs)
	now := time.Now().Unix()
	row, err := tx.GetOne(`INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES (?,CAST(? AS JSONB),?,?) RETURNING id`, companyID, marshal(input), now, now)
	if err != nil {
		return err
	}
	if input.ImportBatchID > 0 {
		return linkImportFactTx(tx, companyID, input.ImportBatchID, row["id"].Int64(), input.ImportRow)
	}
	return nil
}

func (s *Store) AddEvidence(ctx context.Context, companyID int64, expectedVersion int, input EvidenceInput, actor Actor) (CompanyDetail, error) {
	if err := validateEvidence(input); err != nil {
		return CompanyDetail{}, err
	}
	request := struct {
		CompanyID int64
		Version   int
		Evidence  EvidenceInput
	}{companyID, expectedVersion, input}
	return mutate(ctx, s, "evidence_add", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		company, err := editableCompany(tx, companyID, expectedVersion)
		if err != nil {
			return CompanyDetail{}, err
		}
		count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_evidence WHERE company_id=?`, companyID)
		if err != nil {
			return CompanyDetail{}, err
		}
		if count >= 200 {
			return CompanyDetail{}, invalid("company evidence limit reached")
		}
		if err := evidenceReferencesTx(tx, companyID, input); err != nil {
			return CompanyDetail{}, err
		}
		if err := insertEvidenceTx(tx, companyID, input); err != nil {
			return CompanyDetail{}, err
		}
		status := company.Status
		if status == "candidate" {
			status = "review"
		}
		if err := bumpCompany(tx, company, status); err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, companyID)
	})
}

func insertContactTx(tx gdb.TX, companyID int64, input ContactInput) error {
	now := time.Now().Unix()
	_, err := tx.Exec(`INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES (?,?,CAST(? AS JSONB),?,?) ON CONFLICT(company_id,email) DO UPDATE SET data=EXCLUDED.data,updated_at=EXCLUDED.updated_at`, companyID, input.Email, marshal(input), now, now)
	return err
}

func (s *Store) AddContact(ctx context.Context, companyID int64, expectedVersion int, input ContactInput, actor Actor) (CompanyDetail, error) {
	input, err := validateContact(input)
	if err != nil {
		return CompanyDetail{}, err
	}
	request := struct {
		CompanyID int64
		Version   int
		Contact   ContactInput
	}{companyID, expectedVersion, input}
	return mutate(ctx, s, "contact_add", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		company, err := editableCompany(tx, companyID, expectedVersion)
		if err != nil {
			return CompanyDetail{}, err
		}
		count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_contacts WHERE company_id=? AND email<>?`, companyID, input.Email)
		if err != nil {
			return CompanyDetail{}, err
		}
		if count >= 50 {
			return CompanyDetail{}, invalid("company contact limit reached")
		}
		if err := insertContactTx(tx, companyID, input); err != nil {
			return CompanyDetail{}, err
		}
		status := company.Status
		if status == "candidate" {
			status = "review"
		}
		if err := bumpCompany(tx, company, status); err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, companyID)
	})
}
