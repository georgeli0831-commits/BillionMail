package sourcing

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func importBatchTx(tx gdb.TX, input ImportInput, source, hash string) (int64, error) {
	now := time.Now().Unix()
	row, err := tx.GetOne(`INSERT INTO okwhip_sourcing_imports(strategy_id,strategy_version,source,source_kind,source_name,terms_note,file_name,client_declared_sha256,canonical_payload_sha256,column_mapping,columns,row_count,retrieved_at,created_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,CAST(? AS JSONB),CAST(? AS JSONB),?,?,?,?) RETURNING id`, input.StrategyID, input.StrategyVersion, source, input.SourceKind, input.SourceName, input.TermsNote, input.FileName, input.ClientDeclaredSHA256, hash, marshal(input.Mapping), marshal(input.Columns), len(input.Rows), input.RetrievedAt, now, now)
	if err != nil {
		return 0, err
	}
	return row["id"].Int64(), nil
}

func importEvidenceTx(tx gdb.TX, companyID, batchID int64, row parsedImportRow, input ImportInput) error {
	fields := make([]string, 0, len(row.Values))
	for field, value := range row.Values {
		if value != "" && field != "phone_source_url" && field != "whatsapp_source_url" {
			fields = append(fields, field)
		}
	}
	sort.Strings(fields)
	query := `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES `
	values := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)*4)
	kind := "open_data_row"
	if input.SourceKind == "customs" {
		kind = "customs_shipment"
	}
	for _, field := range fields {
		value := row.Values[field]
		excerpt := []rune(value)
		if len(excerpt) > 1000 {
			excerpt = excerpt[:1000]
		}
		evidence := EvidenceInput{Field: field, Value: value, Kind: kind, ImportBatchID: batchID, ImportRow: row.Number, RetrievedAt: input.RetrievedAt, Excerpt: string(excerpt), Label: "fact", BasisEvidenceIDs: []int64{}}
		if field == "phone" {
			evidence.SourceURL = row.Values["phone_source_url"]
		}
		if field == "whatsapp_url" {
			evidence.SourceURL = row.Values["whatsapp_source_url"]
		}
		values = append(values, `(?,CAST(? AS JSONB),?,?)`)
		now := time.Now().Unix()
		args = append(args, companyID, marshal(evidence), now, now)
	}
	_, err := tx.Exec(query+strings.Join(values, ","), args...)
	return err
}

func (s *Store) CommitImport(ctx context.Context, input ImportInput, actor Actor) (ImportResult, error) {
	parsed, preview, err := validateImport(input, actor)
	if err != nil {
		return ImportResult{}, err
	}
	if len(preview.Errors) > 0 || len(parsed) != len(input.Rows) {
		return ImportResult{}, invalid("import has invalid rows; preview and correct them first")
	}
	return mutate(ctx, s, "import_commit", input, actor, func(ctx context.Context, tx gdb.TX) (ImportResult, error) {
		if _, err := importStrategyTx(tx, input); err != nil {
			return ImportResult{}, err
		}
		batchID, err := importBatchTx(tx, input, actor.Source, preview.CanonicalPayloadSHA256)
		if err != nil {
			return ImportResult{}, err
		}
		result := ImportResult{BatchID: batchID, Count: len(parsed), CompanyIDs: []int64{}, Source: actor.Source, ClientDeclaredSHA256: input.ClientDeclaredSHA256, CanonicalPayloadSHA256: preview.CanonicalPayloadSHA256}
		family := "other_import"
		if input.SourceKind == "customs" {
			family = "customs"
		}
		batch, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: family, Provider: input.SourceKind, Operation: "import", OriginKind: "import", OriginID: strconv.FormatInt(batchID, 10), SourceName: input.SourceName, StrategyID: input.StrategyID, Status: "completed", StorageMode: "stored", CreatedAt: time.Now().Unix()})
		if err != nil {
			return ImportResult{}, err
		}
		result.BatchName = batch.Name
		for _, row := range parsed {
			blocked, err := rowSuppressedTx(ctx, tx, row)
			if err != nil {
				return ImportResult{}, err
			}
			companyID, err := exactImportCompanyTx(tx, input.StrategyID, input.StrategyVersion, row, batchID)
			if err != nil {
				return ImportResult{}, err
			}
			disposition := "reused"
			if companyID == 0 {
				similar, err := similarImportCompanyTx(tx, row)
				if err != nil {
					return ImportResult{}, err
				}
				company, err := insertCompanyTx(tx, input.StrategyID, input.StrategyVersion, row.Company)
				if err != nil {
					return ImportResult{}, err
				}
				companyID = company.ID
				disposition = "new"
				result.NewCount++
				if _, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET import_batch_id=?,import_row=? WHERE id=?`, batchID, row.Number, companyID); err != nil {
					return ImportResult{}, err
				}
				if row.Contact != nil {
					if err := insertContactTx(tx, companyID, *row.Contact); err != nil {
						return ImportResult{}, err
					}
				}
				if blocked || similar {
					disposition = "review"
					result.ReviewCount++
					if similar {
						result.ConflictCount++
					}
					if _, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET status='review' WHERE id=?`, companyID); err != nil {
						return ImportResult{}, err
					}
				}
			} else {
				result.ReusedCount++
				if _, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET version=version+1,updated_at=? WHERE id=?`, time.Now().Unix(), companyID); err != nil {
					return ImportResult{}, err
				}
			}
			if err := importMemberTx(tx, batchID, companyID, input.StrategyID, row, disposition); err != nil {
				return ImportResult{}, err
			}
			if err := importEvidenceTx(tx, companyID, batchID, row, input); err != nil {
				return ImportResult{}, err
			}
			result.CompanyIDs = append(result.CompanyIDs, companyID)
		}
		if err := customerbatch.UpdateTx(tx, "import", strconv.FormatInt(batchID, 10), "completed", customerbatch.Counts{New: result.NewCount, Reused: result.ReusedCount, Review: result.ReviewCount, Conflict: result.ConflictCount, Results: len(parsed)}); err != nil {
			return ImportResult{}, err
		}

		return result, nil
	})
}
