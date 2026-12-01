package sourcing

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func insertCompanyTx(tx gdb.TX, strategyID int64, strategyVersion int, input CompanyInput) (Company, error) {
	input.Products = emptySlice(input.Products)
	input.HSCodes = emptySlice(input.HSCodes)
	status := "candidate"
	blocked, err := domainSuppressedTx(tx, input.Domain)
	if err != nil {
		return Company{}, err
	}
	if blocked {
		status = "review"
	}
	now := time.Now().Unix()
	row, err := tx.GetOne(`INSERT INTO okwhip_sourcing_companies(strategy_id,strategy_version,name,normalized_name,domain,country,state,entity_role,data,status,created_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,CAST(? AS JSONB),?,?,?) RETURNING *`, strategyID, strategyVersion, input.Name, normalizedName(input.Name), input.Domain, input.Country, input.State, input.EntityRole, marshal(input), status, now, now)
	if err != nil {
		return Company{}, err
	}
	company, err := companyFromRow(row)
	if err != nil {
		return company, err
	}
	return company, suggestMergesTx(tx, company)
}

func suggestMergesTx(tx gdb.TX, company Company) error {
	rows, err := tx.GetAll(`SELECT id,domain FROM okwhip_sourcing_companies WHERE id<>? AND ((?<>'' AND domain=?) OR (?<>'' AND normalized_name=? AND lower(state)=lower(?))) ORDER BY id LIMIT 20`, company.ID, company.Domain, company.Domain, company.State, normalizedName(company.Name), company.State)
	if err != nil {
		return err
	}
	for _, row := range rows {
		otherID := row["id"].Int64()
		first, second := company.ID, otherID
		if first > second {
			first, second = second, first
		}
		reason := "same_normalized_name_and_state"
		if company.Domain != "" && row["domain"].String() == company.Domain {
			reason = "same_domain"
		}
		now := time.Now().Unix()
		if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_merge_suggestions(company_id,other_id,reason,created_at,updated_at) VALUES (?,?,?,?,?) ON CONFLICT(company_id,other_id) DO NOTHING`, first, second, reason, now, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateCompany(ctx context.Context, strategyID int64, strategyVersion int, input CompanyInput, actor Actor) (CompanyDetail, error) {
	input, err := validateCompany(input)
	if err != nil {
		return CompanyDetail{}, err
	}
	if strategyID <= 0 || strategyVersion < 1 {
		return CompanyDetail{}, invalid("strategy and version required")
	}
	request := struct {
		StrategyID      int64
		StrategyVersion int
		Company         CompanyInput
	}{strategyID, strategyVersion, input}
	return mutate(ctx, s, "company_create", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		if _, err := strategyTx(tx, strategyID, strategyVersion); err != nil {
			return CompanyDetail{}, err
		}
		company, err := insertCompanyTx(tx, strategyID, strategyVersion, input)
		if err != nil {
			return CompanyDetail{}, err
		}
		if _, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "manual", Operation: "company_create", OriginKind: "manual", OriginID: strconv.FormatInt(company.ID, 10), StrategyID: strategyID, Status: "completed", StorageMode: "stored", CreatedAt: company.CreatedAt}); err != nil {
			return CompanyDetail{}, err
		}
		if err := customerbatch.UpdateTx(tx, "manual", strconv.FormatInt(company.ID, 10), "completed", customerbatch.Counts{New: 1, Results: 1}); err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, company.ID)
	})
}

func editableCompany(tx gdb.TX, id int64, version int) (Company, error) {
	if id <= 0 || version < 1 {
		return Company{}, invalid("company id and version required")
	}
	company, err := companyTx(tx, id, version, true)
	if err == nil && company.Status == "approved" {
		err = invalid("approved prospect fields cannot be changed through the candidate service")
	}
	return company, err
}

func bumpCompany(tx gdb.TX, company Company, status string) error {
	_, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET version=version+1,status=?,updated_at=? WHERE id=? AND version=?`, status, time.Now().Unix(), company.ID, company.Version)
	return err
}

func (s *Store) UpdateCompany(ctx context.Context, id int64, expectedVersion int, input CompanyInput, actor Actor) (CompanyDetail, error) {
	input.Products = emptySlice(input.Products)
	input.HSCodes = emptySlice(input.HSCodes)
	input, err := validateCompany(input)
	if err != nil {
		return CompanyDetail{}, err
	}
	request := struct {
		ID      int64
		Version int
		Company CompanyInput
	}{id, expectedVersion, input}
	return mutate(ctx, s, "company_update", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		company, err := editableCompany(tx, id, expectedVersion)
		if err != nil {
			return CompanyDetail{}, err
		}
		_, err = tx.Exec(`UPDATE okwhip_sourcing_companies SET version=version+1,name=?,normalized_name=?,domain=?,country=?,state=?,entity_role=?,data=CAST(? AS JSONB),updated_at=? WHERE id=?`, input.Name, normalizedName(input.Name), input.Domain, input.Country, input.State, input.EntityRole, marshal(input), time.Now().Unix(), id)
		if err != nil {
			return CompanyDetail{}, err
		}
		company.CompanyInput = input
		if err := suggestMergesTx(tx, company); err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, id)
	})
}

func (s *Store) ExcludeCompany(ctx context.Context, id int64, expectedVersion int, reason string, actor Actor) (CompanyDetail, error) {
	if !bounded(reason, 1, 500) {
		return CompanyDetail{}, invalid("exclusion reason required")
	}
	request := struct {
		ID      int64
		Version int
		Reason  string
	}{id, expectedVersion, reason}
	return mutate(ctx, s, "company_exclude", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		if _, err := editableCompany(tx, id, expectedVersion); err != nil {
			return CompanyDetail{}, err
		}
		_, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET version=version+1,status='excluded',exclusion_reason=?,updated_at=? WHERE id=?`, reason, time.Now().Unix(), id)
		if err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, id)
	})
}
