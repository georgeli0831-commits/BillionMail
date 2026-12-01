package sourcing

import (
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

// The source address is a relation, not part of fact identity. All meaning,
// including observation time, quote, source URL, kind and label, is retained.
func importFactSemantic(in EvidenceInput) EvidenceInput {
	in.ImportBatchID, in.ImportRow = 0, 0
	in.BasisEvidenceIDs = emptySlice(in.BasisEvidenceIDs)
	return in
}

func linkImportFactTx(tx gdb.TX, companyID, batchID, evidenceID int64, row int) error {
	member, err := tx.GetOne(`SELECT id FROM okwhip_sourcing_import_members WHERE company_id=? AND batch_id=? AND source_row=?`, companyID, batchID, row)
	if err != nil {
		return err
	}
	if member.IsEmpty() {
		return invalid("import fact source must belong to company and row")
	}
	now := time.Now().Unix()
	_, err = tx.Exec(`INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(member_id,evidence_id) DO NOTHING`, member["id"].Int64(), companyID, batchID, row, evidenceID, now, now)
	return err
}

func structSemanticWithoutAddress(in EvidenceInput) map[string]any {
	var result map[string]any
	_ = json.Unmarshal([]byte(marshal(in)), &result)
	delete(result, "import_batch_id")
	delete(result, "import_row")
	return result
}
