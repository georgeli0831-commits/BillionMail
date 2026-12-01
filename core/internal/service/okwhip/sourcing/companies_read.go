package sourcing

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func companyFromRow(row gdb.Record) (Company, error) {
	if row.IsEmpty() {
		return Company{}, ErrNotFound
	}
	company := Company{ID: row["id"].Int64(), Version: row["version"].Int(), StrategyID: row["strategy_id"].Int64(), StrategyVersion: row["strategy_version"].Int(), Status: row["status"].String(), ExclusionReason: row["exclusion_reason"].String(), ProspectID: row["prospect_id"].Int64(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
	if row["suppressed"] != nil {
		company.DomainSuppressed = row["suppressed"].Bool()
	}
	err := json.Unmarshal(row["data"].Bytes(), &company.CompanyInput)
	return company, err
}

func companyTx(tx gdb.TX, id int64, version int, lock bool) (Company, error) {
	query := `SELECT * FROM okwhip_sourcing_companies WHERE id=?`
	if lock {
		query += ` FOR UPDATE`
	} else {
		query += ` FOR SHARE`
	}
	row, err := tx.GetOne(query, id)
	if err != nil {
		return Company{}, err
	}
	company, err := companyFromRow(row)
	if err == nil && version > 0 && company.Version != version {
		err = ErrConflict
	}
	return company, err
}

func (s *Store) ListCompanies(ctx context.Context, strategyID int64, status, query string, limit, offset int) (CompanyPage, error) {
	page := CompanyPage{List: []Company{}}
	if err := s.ready(); err != nil {
		return page, err
	}
	if err := validPage(limit, offset); err != nil {
		return page, err
	}
	if strategyID < 0 || !oneOf(status, "", "candidate", "review", "approved", "excluded") || !bounded(query, 0, 200) {
		return page, invalid("invalid candidate search")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	query = strings.ToLower(strings.TrimSpace(query))
	archive, err := auditarchive.PresentDB(ctx, s.DB)
	if err != nil {
		return page, err
	}
	// Companies the customer audit archived as duplicates stay readable by id
	// but are left out of this list.
	where := ` WHERE (?=0 OR strategy_id=?) AND (?='' OR status=?) AND (?='' OR strpos(lower(name||' '||domain),?)>0) AND ` + auditarchive.Clause(archive, auditarchive.Company, "c.id")
	args := []any{strategyID, strategyID, status, status, query, query}
	rows, err := s.DB.GetAll(ctx, `SELECT c.*,EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE p.kind='domain' AND c.domain<>'' AND (p.value=c.domain OR right(c.domain,length(p.value)+1)='.'||p.value)) AS suppressed FROM okwhip_sourcing_companies c`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		company, err := companyFromRow(row)
		if err != nil {
			return page, err
		}
		page.List = append(page.List, company)
	}
	page.Total, err = s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_companies c`+where, args...)
	return page, err
}

func detailTx(ctx context.Context, tx gdb.TX, id int64) (CompanyDetail, error) {
	detail := CompanyDetail{Evidence: []Evidence{}, Contacts: []Contact{}, MergeSuggestions: []MergeSuggestion{}, ImportBatches: []ImportBatch{}}
	company, err := companyTx(tx, id, 0, false)
	if err != nil {
		return detail, err
	}
	detail.Company = company
	detail.Company.DomainSuppressed, err = domainSuppressedTx(tx, company.Domain)
	if err != nil {
		return detail, err
	}
	rows, err := tx.GetAll(`SELECT * FROM okwhip_sourcing_evidence WHERE company_id=? ORDER BY id`, id)
	if err != nil {
		return detail, err
	}
	for _, row := range rows {
		entry := Evidence{ID: row["id"].Int64(), CompanyID: id, CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["data"].Bytes(), &entry.EvidenceInput); err != nil {
			return detail, err
		}
		detail.Evidence = append(detail.Evidence, entry)
	}
	if _, _, err := ImportReferencesTx(tx, id, detail.Evidence); err != nil {
		return detail, err
	}
	archive, err := auditarchive.PresentTX(tx)
	if err != nil {
		return detail, err
	}
	// Write paths dedupe against every contact, so archived contacts stay in
	// the detail and are only flagged for display.
	rows, err = tx.GetAll(`SELECT c.*,NOT `+auditarchive.Clause(archive, auditarchive.CompanyContact, "c.id")+` AS audit_archived FROM okwhip_sourcing_contacts c WHERE company_id=? ORDER BY id`, id)
	if err != nil {
		return detail, err
	}
	for _, row := range rows {
		entry := Contact{ID: row["id"].Int64(), CompanyID: id, AuditArchived: row["audit_archived"].Bool(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["data"].Bytes(), &entry.ContactInput); err != nil {
			return detail, err
		}
		err = suppression.CheckTx(ctx, tx, entry.Email)
		if err != nil && !suppression.IsSuppressed(err) {
			return detail, err
		}
		entry.Suppressed = suppression.IsSuppressed(err)
		detail.Contacts = append(detail.Contacts, entry)
	}
	mergeCount, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_merge_suggestions WHERE company_id=? OR other_id=?`, id, id)
	if err != nil {
		return detail, err
	}
	detail.MergeSuggestionsTotal = int(mergeCount)
	rows, err = tx.GetAll(`SELECT * FROM okwhip_sourcing_merge_suggestions WHERE company_id=? OR other_id=? ORDER BY id DESC LIMIT 100`, id, id)
	for _, row := range rows {
		detail.MergeSuggestions = append(detail.MergeSuggestions, MergeSuggestion{ID: row["id"].Int64(), CompanyID: row["company_id"].Int64(), OtherID: row["other_id"].Int64(), Reason: row["reason"].String(), Status: row["status"].String()})
	}
	detail.MergeSuggestionsTruncated = detail.MergeSuggestionsTotal > len(detail.MergeSuggestions)
	if err != nil {
		return detail, err
	}
	detail.ImportBatches, err = importBatchesTx(tx, id)
	return detail, err
}

func (s *Store) GetCompany(ctx context.Context, id int64) (CompanyDetail, error) {
	if err := s.ready(); err != nil {
		return CompanyDetail{}, err
	}
	if id <= 0 {
		return CompanyDetail{}, invalid("invalid company id")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var detail CompanyDetail
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		var err error
		detail, err = detailTx(ctx, tx, id)
		return err
	})
	return detail, err
}
