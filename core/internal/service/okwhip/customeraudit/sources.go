package customeraudit

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// ImportSource says which import batch a company came from, for display in
// a finding. It is read live and never stored in the audit tables.
type ImportSource struct {
	BatchID    int64  `json:"batch_id"`
	SourceName string `json:"source_name"`
	SourceKind string `json:"source_kind"`
	FileName   string `json:"file_name"`
	// Rows is the number of distinct source rows of this batch linked to the
	// company; FirstRow is the lowest of them (0 when unknown).
	Rows     int `json:"rows"`
	FirstRow int `json:"first_row"`
	// Facts is the number of evidence rows linked to this batch through the
	// immutable okwhip_sourcing_import_evidence_sources table.
	Facts int `json:"facts"`
	// Origin names the table the link came from: evidence_sources,
	// import_members or company_batch (the legacy single batch column).
	Origin string `json:"origin"`
}

const maxSourcesPerCompany = 20

func tableExists(ctx context.Context, db gdb.DB, name string) (bool, error) {
	v, err := db.GetValue(ctx, `SELECT to_regclass(?) IS NOT NULL`, name)
	return v.Bool(), err
}

// companySources returns the import sources of each company. It uses the
// multi-source tables when they exist and falls back to the legacy column.
func companySources(ctx context.Context, db gdb.DB, ids []int64) (map[int64][]ImportSource, error) {
	out := map[int64][]ImportSource{}
	if len(ids) == 0 {
		return out, nil
	}
	members, err := tableExists(ctx, db, "okwhip_sourcing_import_members")
	if err != nil {
		return nil, err
	}
	links, err := tableExists(ctx, db, "okwhip_sourcing_import_evidence_sources")
	if err != nil {
		return nil, err
	}
	var rows gdb.Result
	switch {
	case members:
		facts, origin := `0`, `'import_members'`
		if links {
			facts = `(SELECT count(DISTINCT l.evidence_id) FROM okwhip_sourcing_import_evidence_sources l WHERE l.company_id=m.company_id AND l.batch_id=m.batch_id)`
			origin = `CASE WHEN ` + facts + `>0 THEN 'evidence_sources' ELSE 'import_members' END`
		}
		// Members first; a legacy batch column with no member row (not yet
		// backfilled) is still shown so no source disappears.
		rows, err = db.GetAll(ctx, `SELECT * FROM (
 SELECT m.company_id,m.batch_id,i.source_name,i.source_kind,i.file_name,count(DISTINCT m.source_row) AS rows,min(m.source_row) AS first_row,
 `+facts+` AS facts, `+origin+` AS origin
 FROM okwhip_sourcing_import_members m JOIN okwhip_sourcing_imports i ON i.id=m.batch_id WHERE m.company_id IN(?)
 GROUP BY m.company_id,m.batch_id,i.source_name,i.source_kind,i.file_name
 UNION ALL
 SELECT c.id,i.id,i.source_name,i.source_kind,i.file_name,1,0,0,'company_batch'
 FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_imports i ON i.id=c.import_batch_id WHERE c.id IN(?)
 AND NOT EXISTS(SELECT 1 FROM okwhip_sourcing_import_members m WHERE m.company_id=c.id AND m.batch_id=c.import_batch_id)
 ) s ORDER BY company_id,batch_id`, ids, ids)
	default:
		rows, err = db.GetAll(ctx, `SELECT c.id AS company_id,i.id AS batch_id,i.source_name,i.source_kind,i.file_name,1 AS rows,0 AS first_row,0 AS facts,'company_batch' AS origin
 FROM okwhip_sourcing_companies c JOIN okwhip_sourcing_imports i ON i.id=c.import_batch_id WHERE c.id IN(?) ORDER BY c.id`, ids)
	}
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id := row["company_id"].Int64()
		if len(out[id]) >= maxSourcesPerCompany {
			continue
		}
		out[id] = append(out[id], ImportSource{BatchID: row["batch_id"].Int64(), SourceName: row["source_name"].String(), SourceKind: row["source_kind"].String(),
			FileName: row["file_name"].String(), Rows: row["rows"].Int(), FirstRow: row["first_row"].Int(), Facts: row["facts"].Int(), Origin: row["origin"].String()})
	}
	return out, nil
}
