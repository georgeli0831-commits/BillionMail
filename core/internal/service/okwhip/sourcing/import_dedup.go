package sourcing

import (
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"sort"
	"strings"
	"time"
)

func canonicalCompany(in CompanyInput) CompanyInput {
	in.Name = normalizedName(in.Name)
	in.Country = strings.ToLower(strings.TrimSpace(in.Country))
	in.State = strings.ToLower(strings.TrimSpace(in.State))
	in.Products = append([]string{}, in.Products...)
	sort.Strings(in.Products)
	in.HSCodes = append([]string{}, in.HSCodes...)
	sort.Strings(in.HSCodes)
	return in
}

// Verification and consent are never imported/upgraded or overwritten. Identity
// content remains strict; a later verification upgrade may safely be preserved.
func canonicalContact(in *ContactInput) any {
	if in == nil {
		return nil
	}
	return struct{ Name, Role, Email, URL, Kind string }{in.Name, in.Role, in.Email, in.EmailSourceURL, in.EmailSourceKind}
}
func importContentHash(row parsedImportRow) string {
	return payloadHash(struct {
		Company                                      CompanyInput
		Contact                                      any
		Phone, PhoneSource, WhatsApp, WhatsAppSource string
	}{canonicalCompany(row.Company), canonicalContact(row.Contact), row.Values["phone"], row.Values["phone_source_url"], row.Values["whatsapp_url"], row.Values["whatsapp_source_url"]})
}

// Exact reuse is confined to the original strategy and matching full current
// content, including existing legacy/manual candidates. Current company/contact
// values and all recorded channel facts are checked; nothing is overwritten.
func exactImportCompanyTx(tx gdb.TX, strategyID int64, strategyVersion int, row parsedImportRow, currentBatch ...int64) (int64, error) {
	query := `SELECT c.id,c.data FROM okwhip_sourcing_companies c WHERE c.strategy_id=? AND c.strategy_version=? AND c.normalized_name=?`
	args := []any{strategyID, strategyVersion, normalizedName(row.Company.Name)}
	anchored := row.Company.Domain != "" && (row.Company.Country != "" || row.Contact != nil && strings.HasSuffix(row.Contact.Email, "@"+row.Company.Domain))
	if !anchored {
		// Name-only/phone-only data can be a technical duplicate inside this
		// very file, but is not sufficient identity for cross-batch entity reuse.
		if len(currentBatch) == 0 || currentBatch[0] <= 0 {
			return 0, nil
		}
		query += ` AND EXISTS(SELECT 1 FROM okwhip_sourcing_import_members m WHERE m.company_id=c.id AND m.batch_id=? AND m.content_hash=?)`
		args = append(args, currentBatch[0], importContentHash(row))
	}
	rows, err := tx.GetAll(query+` ORDER BY c.id`, args...)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		var company CompanyInput
		if err := json.Unmarshal(r["data"].Bytes(), &company); err != nil {
			return 0, err
		}
		if marshal(canonicalCompany(company)) != marshal(canonicalCompany(row.Company)) {
			continue
		}
		contacts, err := tx.GetAll(`SELECT data FROM okwhip_sourcing_contacts WHERE company_id=? ORDER BY id`, r["id"].Int64())
		if err != nil {
			return 0, err
		}
		channelsMatch, err := importChannelsMatchTx(tx, r["id"].Int64(), row)
		if err != nil {
			return 0, err
		}
		if !channelsMatch {
			continue
		}
		if row.Contact == nil && len(contacts) == 0 {
			return r["id"].Int64(), nil
		}
		if row.Contact == nil || len(contacts) != 1 {
			continue
		}
		var contact ContactInput
		if err := json.Unmarshal(contacts[0]["data"].Bytes(), &contact); err != nil {
			return 0, err
		}
		if marshal(canonicalContact(&contact)) == marshal(canonicalContact(row.Contact)) {
			return r["id"].Int64(), nil
		}
	}
	return 0, nil
}

func similarImportCompanyTx(tx gdb.TX, row parsedImportRow) (bool, error) {
	n, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_companies WHERE (?<>'' AND domain=?) OR (normalized_name=? AND lower(country)=lower(?))`, row.Company.Domain, row.Company.Domain, normalizedName(row.Company.Name), row.Company.Country)
	return n > 0, err
}
func importMemberTx(tx gdb.TX, batchID, companyID, strategyID int64, row parsedImportRow, disposition string) error {
	now := time.Now().Unix()
	hash := importContentHash(row)
	if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_import_members(batch_id,company_id,source_row,disposition,content_hash,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, batchID, companyID, row.Number, disposition, hash, now, now); err != nil {
		return err
	}
	return nil
}

func previewImportActionsTx(tx gdb.TX, strategyID int64, strategyVersion int, rows []parsedImportRow, preview *ImportPreview) error {
	seen := map[string]bool{}
	names := map[string]bool{}
	domains := map[string]bool{}
	blocked := map[int]bool{}
	for _, n := range preview.SuppressedRows {
		blocked[n] = true
	}
	preview.Actions = []ImportAction{}
	for _, row := range rows {
		hash := importContentHash(row)
		name := normalizedName(row.Company.Name) + "\x00" + strings.ToLower(row.Company.Country)
		id, err := exactImportCompanyTx(tx, strategyID, strategyVersion, row)
		if err != nil {
			return err
		}
		action := ImportAction{Row: row.Number, CompanyID: id, Disposition: "new", Reason: "new_candidate"}
		if id > 0 || seen[hash] {
			preview.ReusedCount++
			action.Disposition = "reused"
			action.Reason = "same_strategy_complete_content"
		} else {
			preview.NewCount++
			similar, err := similarImportCompanyTx(tx, row)
			if err != nil {
				return err
			}
			if similar || names[name] || row.Company.Domain != "" && domains[row.Company.Domain] {
				preview.ReviewCount++
				preview.ConflictCount++
				action.Disposition = "review"
				action.Reason = "similar_identity_different_complete_content"
			} else if blocked[row.Number] {
				preview.ReviewCount++
				action.Disposition = "review"
				action.Reason = "suppressed_candidate"
			}
		}
		seen[hash] = true
		names[name] = true
		if row.Company.Domain != "" {
			domains[row.Company.Domain] = true
		}
		preview.Actions = append(preview.Actions, action)
	}
	return nil
}

func importChannelsMatchTx(tx gdb.TX, companyID int64, row parsedImportRow) (bool, error) {
	facts, err := tx.GetAll(`SELECT data->>'field' AS field,data->>'value' AS value,data->>'source_url' AS source FROM okwhip_sourcing_evidence WHERE company_id=? AND data->>'field' IN ('phone','whatsapp_url') AND data->>'label'='fact'`, companyID)
	if err != nil {
		return false, err
	}
	wanted := map[string]string{}
	for _, field := range []string{"phone", "whatsapp_url"} {
		if row.Values[field] != "" {
			source := "phone_source_url"
			if field == "whatsapp_url" {
				source = "whatsapp_source_url"
			}
			wanted[field] = row.Values[field] + "\x00" + row.Values[source]
		}
	}
	seen := map[string]bool{}
	for _, f := range facts {
		if wanted[f["field"].String()] != f["value"].String()+"\x00"+f["source"].String() {
			return false, nil
		}
		seen[f["field"].String()] = true
	}
	return len(seen) == len(wanted), nil
}
