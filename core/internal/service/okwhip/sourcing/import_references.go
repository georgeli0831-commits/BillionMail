package sourcing

import (
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
)

func ImportReferenceKey(batchID int64, row int) string { return fmt.Sprintf("%d:%d", batchID, row) }

func ImportEvidenceReferenceKey(evidenceID, batchID int64, row int) string {
	return fmt.Sprintf("%d:%d:%d", evidenceID, batchID, row)
}

// Hydrates only immutable links for these company-owned evidence IDs. Source
// row membership by itself is not proof that a particular fact came from it.
func ImportReferencesTx(tx gdb.TX, companyID int64, evidence []Evidence) ([]ImportBatch, map[string]bool, error) {
	batches := []ImportBatch{}
	valid := map[string]bool{}
	ids := []any{companyID}
	marks := []string{}
	lookup := map[int64]int{}
	for i := range evidence {
		e := &evidence[i]
		e.ImportSources = nil
		e.ImportReferenceInvalid = e.ImportBatchID > 0
		if e.ID <= 0 || e.CompanyID != companyID || e.ImportBatchID <= 0 {
			continue
		}
		lookup[e.ID] = i
		marks = append(marks, "?")
		ids = append(ids, e.ID)
	}
	if len(marks) == 0 {
		return batches, valid, nil
	}
	rows, err := tx.GetAll(`SELECT i.*,l.evidence_id,l.source_row FROM okwhip_sourcing_import_evidence_sources l JOIN okwhip_sourcing_imports i ON i.id=l.batch_id WHERE l.company_id=? AND l.evidence_id IN (`+strings.Join(marks, ",")+`) ORDER BY i.id,l.source_row,l.evidence_id`, ids...)
	if err != nil {
		return nil, nil, err
	}
	seen := map[int64]bool{}
	for _, r := range rows {
		batchID, evidenceID, row := r["id"].Int64(), r["evidence_id"].Int64(), r["source_row"].Int()
		valid[ImportEvidenceReferenceKey(evidenceID, batchID, row)] = true
		i := lookup[evidenceID]
		evidence[i].ImportSources = append(evidence[i].ImportSources, ImportEvidenceSource{BatchID: batchID, Row: row, SourceName: r["source_name"].String(), SourceKind: r["source_kind"].String(), RetrievedAt: r["retrieved_at"].Int64()})
		if !seen[batchID] {
			seen[batchID] = true
			batches = append(batches, ImportBatch{ID: batchID, StrategyID: r["strategy_id"].Int64(), StrategyVersion: r["strategy_version"].Int(), Source: r["source"].String(), SourceKind: r["source_kind"].String(), SourceName: r["source_name"].String(), FileName: r["file_name"].String(), CanonicalPayloadSHA256: r["canonical_payload_sha256"].String(), RowCount: r["row_count"].Int(), RetrievedAt: r["retrieved_at"].Int64(), CreatedAt: r["created_at"].Int64(), UpdatedAt: r["updated_at"].Int64()})
		}
	}
	for i := range evidence {
		e := &evidence[i]
		e.ImportReferenceInvalid = e.ImportBatchID > 0 && !valid[ImportEvidenceReferenceKey(e.ID, e.ImportBatchID, e.ImportRow)]
	}
	return batches, valid, nil
}
