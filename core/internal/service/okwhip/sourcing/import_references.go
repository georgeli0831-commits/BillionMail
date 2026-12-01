package sourcing

import (
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
)

func ImportReferenceKey(batchID int64, row int) string { return fmt.Sprintf("%d:%d", batchID, row) }

// ImportReferencesTx returns only company-owned source rows referenced by the
// bounded evidence set. Both the original import and later reused memberships
// retain the same validation boundary; a batch-wide row range is not authority.
func ImportReferencesTx(tx gdb.TX, companyID int64, evidence []Evidence) ([]ImportBatch, map[string]bool, error) {
	batches := []ImportBatch{}
	valid := map[string]bool{}
	clauses := []string{}
	args := []any{companyID}
	seen := map[string]bool{}
	for _, e := range evidence {
		if e.ImportBatchID <= 0 || e.ImportRow < 2 {
			continue
		}
		key := ImportReferenceKey(e.ImportBatchID, e.ImportRow)
		if seen[key] {
			continue
		}
		seen[key] = true
		clauses = append(clauses, `(m.batch_id=? AND m.source_row=?)`)
		args = append(args, e.ImportBatchID, e.ImportRow)
	}
	if len(clauses) == 0 {
		return batches, valid, nil
	}
	rows, err := tx.GetAll(`SELECT i.*,m.source_row FROM okwhip_sourcing_import_members m JOIN okwhip_sourcing_imports i ON i.id=m.batch_id WHERE m.company_id=? AND (`+strings.Join(clauses, " OR ")+`) ORDER BY i.id,m.source_row`, args...)
	if err != nil {
		return nil, nil, err
	}
	batchSeen := map[int64]bool{}
	for _, r := range rows {
		id := r["id"].Int64()
		valid[ImportReferenceKey(id, r["source_row"].Int())] = true
		if batchSeen[id] {
			continue
		}
		batchSeen[id] = true
		batches = append(batches, ImportBatch{ID: id, StrategyID: r["strategy_id"].Int64(), StrategyVersion: r["strategy_version"].Int(), Source: r["source"].String(), SourceKind: r["source_kind"].String(), SourceName: r["source_name"].String(), FileName: r["file_name"].String(), CanonicalPayloadSHA256: r["canonical_payload_sha256"].String(), RowCount: r["row_count"].Int(), RetrievedAt: r["retrieved_at"].Int64(), CreatedAt: r["created_at"].Int64(), UpdatedAt: r["updated_at"].Int64()})
	}
	return batches, valid, nil
}
