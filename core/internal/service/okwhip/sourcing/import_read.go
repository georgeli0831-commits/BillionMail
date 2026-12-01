package sourcing

import (
	"encoding/json"

	"github.com/gogf/gf/v2/database/gdb"
)

// The server-owned company/batch link prevents foreign import metadata from
// being claimed by a client-supplied evidence id or row number.
func importBatchesTx(tx gdb.TX, companyID int64) ([]ImportBatch, error) {
	result := []ImportBatch{}
	rows, err := tx.GetAll(`SELECT DISTINCT i.*,b.name AS batch_name FROM okwhip_sourcing_imports i JOIN okwhip_sourcing_import_members m ON m.batch_id=i.id LEFT JOIN okwhip_customer_batches b ON b.origin_kind='import' AND b.origin_id=i.id::text WHERE m.company_id=? ORDER BY i.id LIMIT 200`, companyID)
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		batch := ImportBatch{BatchName: row["batch_name"].String(), ID: row["id"].Int64(), StrategyID: row["strategy_id"].Int64(), StrategyVersion: row["strategy_version"].Int(), Source: row["source"].String(), SourceKind: row["source_kind"].String(), SourceName: row["source_name"].String(), TermsNote: row["terms_note"].String(), FileName: row["file_name"].String(), ClientDeclaredSHA256: row["client_declared_sha256"].String(), CanonicalPayloadSHA256: row["canonical_payload_sha256"].String(), RowCount: row["row_count"].Int(), RetrievedAt: row["retrieved_at"].Int64(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
		if err := json.Unmarshal(row["column_mapping"].Bytes(), &batch.ColumnMapping); err != nil {
			return result, err
		}
		if err := json.Unmarshal(row["columns"].Bytes(), &batch.Columns); err != nil {
			return result, err
		}
		result = append(result, batch)
	}
	return result, nil
}
