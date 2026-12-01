package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
)

type record struct {
	detail        sourcing.CompanyDetail
	importBatchID int64
	importRow     int
}

func frozenStrategy(tx gdb.TX, input StartInput) (sourcing.Strategy, error) {
	current, err := tx.GetOne(`SELECT status FROM okwhip_sourcing_strategies WHERE id=? FOR SHARE`, input.StrategyID)
	if err != nil {
		return sourcing.Strategy{}, err
	}
	if current.IsEmpty() || current["status"].String() != "active" {
		return sourcing.Strategy{}, sourcing.ErrNotFound
	}
	row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_strategy_versions WHERE strategy_id=? AND version=?`, input.StrategyID, input.StrategyVersion)
	if err != nil {
		return sourcing.Strategy{}, err
	}
	if row.IsEmpty() {
		return sourcing.Strategy{}, sourcing.ErrNotFound
	}
	strategy := sourcing.Strategy{ID: input.StrategyID, Version: input.StrategyVersion, Name: row["name"].String(), Status: row["status"].String()}
	err = json.Unmarshal(row["config"].Bytes(), &strategy.Config)
	if err == nil {
		err = sourcing.ValidateConfigInput(strategy.Name, strategy.Config)
	}
	return strategy, err
}
func selectCompanies(tx gdb.TX, strategyID int64, cap int) ([]record, bool, error) {
	archive, err := auditarchive.PresentTX(tx)
	if err != nil {
		return nil, false, err
	}
	// Duplicates archived by the customer audit are not picked again.
	rows, err := tx.GetAll(`SELECT c.*,EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE p.kind='domain' AND c.domain<>'' AND (p.value=c.domain OR right(c.domain,length(p.value)+1)='.'||p.value)) AS domain_suppressed FROM okwhip_sourcing_companies c WHERE strategy_id=? AND `+auditarchive.Clause(archive, auditarchive.Company, "c.id")+` ORDER BY id DESC LIMIT ? FOR SHARE OF c`, strategyID, cap+1)
	if err != nil {
		return nil, false, err
	}
	truncated := len(rows) > cap
	if truncated {
		rows = rows[:cap]
	}
	records := make([]record, 0, len(rows))
	for _, row := range rows {
		c := sourcing.Company{ID: row["id"].Int64(), Version: row["version"].Int(), StrategyID: row["strategy_id"].Int64(), StrategyVersion: row["strategy_version"].Int(), Status: row["status"].String(), DomainSuppressed: row["domain_suppressed"].Bool()}
		if err := json.Unmarshal(row["data"].Bytes(), &c.CompanyInput); err != nil {
			return nil, false, err
		}
		records = append(records, record{importBatchID: row["import_batch_id"].Int64(), importRow: row["import_row"].Int(), detail: sourcing.CompanyDetail{Company: c, Evidence: []sourcing.Evidence{}, Contacts: []sourcing.Contact{}, ImportBatches: []sourcing.ImportBatch{}}})
	}
	return records, truncated, nil
}

// LATERAL bounds each company before rows enter Go memory, including malformed
// legacy databases that exceed the ordinary per-company write limits.
func hydrate(ctx context.Context, tx gdb.TX, records []record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	args, ids, lookup := []any{}, []string{}, map[int64]int{}
	for index, r := range records {
		args = append(args, r.detail.Company.ID)
		ids = append(ids, "?")
		lookup[r.detail.Company.ID] = index
	}
	clause := strings.Join(ids, ",")
	rows, err := tx.GetAll(`SELECT e.* FROM okwhip_sourcing_companies c JOIN LATERAL (SELECT * FROM okwhip_sourcing_evidence WHERE company_id=c.id ORDER BY id DESC LIMIT 201) e ON TRUE WHERE c.id IN (`+clause+`) ORDER BY c.id,e.id DESC`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := row["company_id"].Int64()
		e := sourcing.Evidence{ID: row["id"].Int64(), CompanyID: id, CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["data"].Bytes(), &e.EvidenceInput); err != nil {
			return err
		}
		index := lookup[id]
		records[index].detail.Evidence = append(records[index].detail.Evidence, e)
	}
	rows, err = tx.GetAll(`SELECT e.*,EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE (p.kind='email' AND p.value=e.email) OR (p.kind='domain' AND (p.value=substring(e.email from '@([^@]+)$') OR right(substring(e.email from '@([^@]+)$'),length(p.value)+1)='.'||p.value))) AS suppressed FROM okwhip_sourcing_companies c JOIN LATERAL (SELECT * FROM okwhip_sourcing_contacts WHERE company_id=c.id ORDER BY id LIMIT 51) e ON TRUE WHERE c.id IN (`+clause+`)`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := row["company_id"].Int64()
		index := lookup[id]
		if len(records[index].detail.Contacts) >= 50 {
			return invalid("stored email contacts exceed bounded acquisition limit")
		}
		e := sourcing.Contact{ID: row["id"].Int64(), CompanyID: id, Suppressed: row["suppressed"].Bool(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["data"].Bytes(), &e.ContactInput); err != nil {
			return err
		}
		records[index].detail.Contacts = append(records[index].detail.Contacts, e)
	}
	return hydrateImports(tx, records, clause, args, lookup)
}
func hydrateImports(tx gdb.TX, records []record, clause string, args []any, lookup map[int64]int) error {
	rows, err := tx.GetAll(`SELECT i.*,c.id AS company_id FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_imports i ON i.id=c.import_batch_id WHERE c.id IN (`+clause+`)`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		b := sourcing.ImportBatch{ID: row["id"].Int64(), StrategyID: row["strategy_id"].Int64(), StrategyVersion: row["strategy_version"].Int(), Source: row["source"].String(), SourceKind: row["source_kind"].String(), SourceName: row["source_name"].String(), FileName: row["file_name"].String(), CanonicalPayloadSHA256: row["canonical_payload_sha256"].String(), RowCount: row["row_count"].Int(), RetrievedAt: row["retrieved_at"].Int64(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		index := lookup[row["company_id"].Int64()]
		records[index].detail.ImportBatches = append(records[index].detail.ImportBatches, b)
	}
	return nil
}
