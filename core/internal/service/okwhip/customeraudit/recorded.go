package customeraudit

import (
	"encoding/json"
	"strconv"
	"strings"

	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"

	"github.com/gogf/gf/v2/database/gdb"
)

// recordedColumn is the company id column a kind is narrowed by when the
// scope reuses D4 recorded-field conditions; "" when the kind has none.
func recordedColumn(kind string) string {
	switch kind {
	case KindCompany:
		return "id"
	case KindProspect, KindCompanyContact, KindWhatsApp:
		return "company_id"
	}
	return ""
}

// recordedMatch evaluates a company's stored data with the search's own D4
// comparison. Only "matched" counts; unreadable data is not a match.
func recordedMatch(raw []byte, f *sourcingsearch.RecordedFilters) string {
	var company sourcing.CompanyInput
	if len(raw) == 0 || json.Unmarshal(raw, &company) != nil {
		return "unknown"
	}
	return sourcingsearch.RecordedStatus(company, *f)
}

// recordedCompanies returns the ids of companies whose recorded fields match,
// and how many were left out only because a compared field is not recorded.
func recordedCompanies(tx gdb.TX, f *sourcingsearch.RecordedFilters) ([]int64, int64, error) {
	ids, unknown := []int64{}, int64(0)
	if exists, err := tx.GetValue(`SELECT to_regclass('okwhip_sourcing_companies') IS NOT NULL`); err != nil || !exists.Bool() {
		return ids, 0, err
	}
	for last := int64(0); ; {
		rows, err := tx.GetAll(`SELECT id,data FROM okwhip_sourcing_companies WHERE id>? ORDER BY id LIMIT 1000`, last)
		if err != nil {
			return nil, 0, err
		}
		if len(rows) == 0 {
			return ids, unknown, nil
		}
		for _, row := range rows {
			last = row["id"].Int64()
			switch recordedMatch(row["data"].Bytes(), f) {
			case "matched":
				ids = append(ids, last)
			case "unknown":
				unknown++
			}
		}
	}
}

func idArray(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// recordedStillMatches re-evaluates the D4 conditions on the current company
// data, so an edit after the snapshot counts as drift rather than a review.
func recordedStillMatches(kind string, row gdb.Record, f *sourcingsearch.RecordedFilters) bool {
	column := "recorded_company"
	if kind == KindCompany {
		column = "data"
	}
	return recordedMatch(row[column].Bytes(), f) == "matched"
}
