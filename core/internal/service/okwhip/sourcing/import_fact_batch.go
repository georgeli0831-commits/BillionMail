package sourcing

import (
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
	"time"
)

type importFactWrite struct {
	Input      EvidenceInput
	Body       string
	Hash       string
	EvidenceID int64
	Register   bool
}

// Resolve and write a whole source row in bounded batches. This preserves the
// 1000-row import contract without a database round-trip for every fact/link.
func importFactsTx(tx gdb.TX, companyID, batchID int64, sourceRow int, inputs []EvidenceInput) error {
	if len(inputs) == 0 {
		return nil
	}
	facts := make([]importFactWrite, len(inputs))
	wanted := map[string]int{}
	marks := make([]string, len(inputs))
	args := []any{companyID}
	for i, input := range inputs {
		semantic := importFactSemantic(input)
		facts[i] = importFactWrite{Input: input, Body: marshal(semantic), Hash: payloadHash(semantic)}
		wanted[facts[i].Hash] = i
		marks[i] = "?"
		args = append(args, facts[i].Hash)
	}
	keys, err := tx.GetAll(`SELECT k.evidence_id,k.semantic_sha256,k.semantic_data,e.data FROM okwhip_sourcing_import_fact_keys k JOIN okwhip_sourcing_evidence e ON e.id=k.evidence_id AND e.company_id=k.company_id WHERE k.company_id=? AND k.semantic_sha256 IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return err
	}
	for _, key := range keys {
		i := wanted[key["semantic_sha256"].String()]
		var saved, actual EvidenceInput
		if json.Unmarshal(key["semantic_data"].Bytes(), &saved) != nil || json.Unmarshal(key["data"].Bytes(), &actual) != nil || marshal(importFactSemantic(saved)) != facts[i].Body || marshal(importFactSemantic(actual)) != facts[i].Body {
			return invalid("import fact semantic conflict")
		}
		facts[i].EvidenceID = key["evidence_id"].Int64()
	}
	clauses := []string{}
	legacyArgs := []any{companyID}
	for i := range facts {
		if facts[i].EvidenceID == 0 {
			clauses = append(clauses, `e.data - 'import_batch_id' - 'import_row'=CAST(? AS JSONB)`)
			legacyArgs = append(legacyArgs, marshal(structSemanticWithoutAddress(importFactSemantic(facts[i].Input))))
		}
	}
	if len(clauses) > 0 {
		// Adopt a matching, source-linked historical import fact; never rewrite
		// or delete old evidence or fold owner_note/inference records.
		legacy, err := tx.GetAll(`SELECT e.id,e.data FROM okwhip_sourcing_evidence e WHERE e.company_id=? AND (`+strings.Join(clauses, " OR ")+`) AND EXISTS(SELECT 1 FROM okwhip_sourcing_import_evidence_sources l WHERE l.company_id=e.company_id AND l.evidence_id=e.id) ORDER BY e.id`, legacyArgs...)
		if err != nil {
			return err
		}
		for _, old := range legacy {
			var actual EvidenceInput
			if json.Unmarshal(old["data"].Bytes(), &actual) != nil {
				return invalid("invalid historical import fact")
			}
			semantic := importFactSemantic(actual)
			i, ok := wanted[payloadHash(semantic)]
			if ok && facts[i].EvidenceID == 0 && facts[i].Body == marshal(semantic) {
				facts[i].EvidenceID = old["id"].Int64()
				facts[i].Register = true
			}
		}
	}
	if err := insertMissingImportFactsTx(tx, companyID, facts, wanted); err != nil {
		return err
	}
	if err := registerImportFactsTx(tx, companyID, facts); err != nil {
		return err
	}
	member, err := tx.GetOne(`SELECT id FROM okwhip_sourcing_import_members WHERE company_id=? AND batch_id=? AND source_row=?`, companyID, batchID, sourceRow)
	if err != nil {
		return err
	}
	if member.IsEmpty() {
		return invalid("import fact source must belong to company and row")
	}
	values := make([]string, 0, len(facts))
	sourceArgs := make([]any, 0, len(facts)*7)
	now := time.Now().Unix()
	for _, fact := range facts {
		values = append(values, `(?,?,?,?,?,?,?)`)
		sourceArgs = append(sourceArgs, member["id"].Int64(), companyID, batchID, sourceRow, fact.EvidenceID, now, now)
	}
	_, err = tx.Exec(`INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id,created_at,updated_at) VALUES `+strings.Join(values, ",")+` ON CONFLICT(member_id,evidence_id) DO NOTHING`, sourceArgs...)
	return err
}

func insertMissingImportFactsTx(tx gdb.TX, companyID int64, facts []importFactWrite, wanted map[string]int) error {
	values := []string{}
	args := []any{}
	now := time.Now().Unix()
	for _, fact := range facts {
		if fact.EvidenceID == 0 {
			values = append(values, `(?,CAST(? AS JSONB),?,?)`)
			args = append(args, companyID, marshal(fact.Input), now, now)
		}
	}
	if len(values) == 0 {
		return nil
	}
	rows, err := tx.GetAll(`INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES `+strings.Join(values, ",")+` RETURNING id,data`, args...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var actual EvidenceInput
		if json.Unmarshal(row["data"].Bytes(), &actual) != nil {
			return invalid("invalid inserted import fact")
		}
		semantic := importFactSemantic(actual)
		i, ok := wanted[payloadHash(semantic)]
		if !ok || facts[i].Body != marshal(semantic) {
			return invalid("import fact semantic conflict")
		}
		facts[i].EvidenceID = row["id"].Int64()
		facts[i].Register = true
	}
	return nil
}

func registerImportFactsTx(tx gdb.TX, companyID int64, facts []importFactWrite) error {
	values := []string{}
	args := []any{}
	now := time.Now().Unix()
	for _, fact := range facts {
		if fact.Register {
			values = append(values, `(?,?,CAST(? AS JSONB),?,?,?)`)
			args = append(args, companyID, fact.Hash, fact.Body, fact.EvidenceID, now, now)
		}
	}
	if len(values) == 0 {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO okwhip_sourcing_import_fact_keys(company_id,semantic_sha256,semantic_data,evidence_id,created_at,updated_at) VALUES `+strings.Join(values, ","), args...)
	return err
}
