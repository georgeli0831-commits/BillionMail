package customerbatch

import (
	"context"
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
	b, err := db.GetOne(ctx, `SELECT origin_kind,origin_id,storage_mode FROM okwhip_customer_batches WHERE id=?`, in.ID)
	if err != nil {
		return page, err
	}
	if b.IsEmpty() {
		return page, ErrInvalid
	}
	if b["storage_mode"].String() == "ephemeral" {
		return page, nil
	}
	query := ""
	origin := b["origin_id"].String()
	switch b["origin_kind"].String() {
	case "import":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_import_members m ON m.company_id=c.id WHERE m.batch_id::text=?`
	case "manual":
		query = `SELECT id,name,domain,status FROM okwhip_sourcing_companies WHERE id::text=?`
	case "ai":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_ai_results r ON r.company_id=c.id WHERE r.run_id=?`
	case "local_filter":
		query = `SELECT DISTINCT c.id,c.name,c.domain,c.status FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_search_hits h ON c.id::text=h.data->>'company_id' WHERE h.run_id=?`
	default:
		return page, nil
	}
	rows, err := db.GetAll(ctx, `SELECT * FROM (`+query+`) refs ORDER BY id LIMIT ? OFFSET ?`, origin, in.Limit, in.Offset)
	if err != nil {
		return page, err
	}
	for _, r := range rows {
		page.List = append(page.List, CompanyReference{ID: r["id"].Int64(), Name: r["name"].String(), Domain: r["domain"].String(), Status: r["status"].String()})
	}
	page.Total, err = db.GetCount(ctx, `SELECT COUNT(*) FROM (`+query+`) refs`, origin)
	return page, err
}
