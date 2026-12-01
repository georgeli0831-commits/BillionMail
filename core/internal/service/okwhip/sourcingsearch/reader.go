package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"strings"

	"github.com/gogf/gf/v2/database/gdb"
)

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
	result := make([]record, 0, len(rows))
	for _, row := range rows {
		company := sourcing.Company{ID: row["id"].Int64(), Version: row["version"].Int(), StrategyID: row["strategy_id"].Int64(), StrategyVersion: row["strategy_version"].Int(), Status: row["status"].String(), DomainSuppressed: row["domain_suppressed"].Bool()}
		if err := json.Unmarshal(row["data"].Bytes(), &company.CompanyInput); err != nil {
			return nil, false, err
		}
		result = append(result, record{company: company, evidence: []sourcing.Evidence{}, contacts: []sourcing.Contact{}})
	}
	return result, truncated, nil
}

// Sixteen-company chunks bound intermediate evidence/contact memory while the
// selected company SHARE locks keep all versions stable for the run.
func hydrate(ctx context.Context, tx gdb.TX, records []record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	args := make([]any, len(records))
	placeholders := make([]string, len(records))
	lookup := map[int64]int{}
	for index, record := range records {
		args[index], placeholders[index] = record.company.ID, "?"
		lookup[record.company.ID] = index
	}
	clause := strings.Join(placeholders, ",")
	rows, err := tx.GetAll(`SELECT * FROM okwhip_sourcing_evidence WHERE company_id IN (`+clause+`) ORDER BY id DESC`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := row["company_id"].Int64()
		index := lookup[id]
		if len(records[index].evidence) >= 200 {
			return &sourcing.ValidationError{Message: "stored evidence exceeds bounded search limit"}
		}
		evidence := sourcing.Evidence{ID: row["id"].Int64(), CompanyID: id}
		if err := json.Unmarshal(row["data"].Bytes(), &evidence.EvidenceInput); err != nil {
			return err
		}
		records[index].evidence = append(records[index].evidence, evidence)
	}
	for i := range records {
		if _, _, err := sourcing.ImportReferencesTx(tx, records[i].company.ID, records[i].evidence); err != nil {
			return err
		}
	}
	rows, err = tx.GetAll(`SELECT c.*,EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE (p.kind='email' AND p.value=c.email) OR (p.kind='domain' AND (p.value=substring(c.email from '@([^@]+)$') OR right(substring(c.email from '@([^@]+)$'),length(p.value)+1)='.'||p.value))) AS suppressed FROM okwhip_sourcing_contacts c WHERE company_id IN (`+clause+`) ORDER BY id`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := row["company_id"].Int64()
		index := lookup[id]
		if len(records[index].contacts) >= 50 {
			return &sourcing.ValidationError{Message: "stored contacts exceed bounded search limit"}
		}
		contact := sourcing.Contact{ID: row["id"].Int64(), CompanyID: id, Suppressed: row["suppressed"].Bool(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["data"].Bytes(), &contact.ContactInput); err != nil {
			return err
		}
		records[index].contacts = append(records[index].contacts, contact)
	}
	return nil
}
