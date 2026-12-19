package customerbatch

import (
	"context"
	"strings"

	"github.com/gogf/gf/v2/database/gdb"
)

type CompaniesInput struct {
	ID     int64 `json:"id"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}
type CompanyReference struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Status string `json:"status"`
}
type CompanyPage struct {
	List  []CompanyReference `json:"list"`
	Total int                `json:"total"`
}

func Companies(ctx context.Context, db gdb.DB, in CompaniesInput) (CompanyPage, error) {
	page := CompanyPage{List: []CompanyReference{}}
	if in.ID <= 0 || in.Limit < 1 || in.Limit > 50 || in.Offset < 0 || in.Offset > 1000000 {
		return page, ErrInvalid
	}
	query, origin, err := companySource(ctx, db, in.ID)
	if err != nil || query == "" {
		return page, err
	}
	rows, err := db.GetAll(ctx, `SELECT * FROM (`+query+`) refs ORDER BY id LIMIT ? OFFSET ?`, origin, in.Limit, in.Offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, companyReference(row))
	}
	page.Total, err = db.GetCount(ctx, `SELECT COUNT(*) FROM (`+query+`) refs`, origin)
	return page, err
}

// SelectedCompanies resolves exactly the requested companies against stored batch membership.
func SelectedCompanies(ctx context.Context, db gdb.DB, id int64, selected []int64) ([]CompanyReference, error) {
	if id <= 0 || len(selected) == 0 || len(selected) > 50 {
		return nil, ErrInvalid
	}
	seen := make(map[int64]bool, len(selected))
	for _, company := range selected {
		if company <= 0 || seen[company] {
			return nil, ErrInvalid
		}
		seen[company] = true
	}
	query, origin, err := companySource(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if query == "" {
		return nil, ErrInvalid
	}
	args := []any{origin}
	for _, company := range selected {
		args = append(args, company)
	}
	parameters := strings.Repeat("?,", len(selected)-1) + "?"
	rows, err := db.GetAll(ctx, `SELECT * FROM (`+query+`) refs WHERE id IN (`+parameters+`) ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(selected) {
		return nil, ErrInvalid
	}
	result := make([]CompanyReference, 0, len(rows))
	for _, row := range rows {
		result = append(result, companyReference(row))
	}
	return result, nil
}

func companySource(ctx context.Context, db gdb.DB, id int64) (query, origin string, err error) {
	b, err := db.GetOne(ctx, `SELECT origin_kind,origin_id,storage_mode FROM okwhip_customer_batches WHERE id=?`, id)
	if err != nil {
		return "", "", err
	}
	if b.IsEmpty() {
		return "", "", ErrInvalid
	}
	if b["storage_mode"].String() == "ephemeral" {
		return "", "", nil
	}
	origin = b["origin_id"].String()
	switch b["origin_kind"].String() {
	case "import":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_import_members m ON m.company_id=c.id WHERE m.batch_id::text=?`
	case "manual":
		query = `SELECT id,name,domain,status FROM okwhip_sourcing_companies WHERE id::text=?`
	case "ai":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_ai_results r ON r.company_id=c.id WHERE r.run_id=?`
	case "local_filter":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_search_hits h ON c.id::text=h.data->>'company_id' WHERE h.run_id=?`
	}
	return query, origin, nil
}

func companyReference(row gdb.Record) CompanyReference {
	return CompanyReference{ID: row["id"].Int64(), Name: row["name"].String(), Domain: row["domain"].String(), Status: row["status"].String()}
}
