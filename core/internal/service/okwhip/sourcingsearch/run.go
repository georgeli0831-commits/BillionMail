package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const searchLockID int64 = 0x4f4b5533534541
const maxSnapshotBytes = 8 * 1024 * 1024

func encoded(value any) string { result, _ := json.Marshal(value); return string(result) }

func randomHex(bytes int) (string, error) {
	value := make([]byte, bytes)
	_, err := rand.Read(value)
	return hex.EncodeToString(value), err
}

func digest(value any) string {
	hash := sha256.Sum256([]byte(encoded(value)))
	return hex.EncodeToString(hash[:])
}

func normalizeFilters(filters sourcing.Filters) sourcing.Filters {
	if filters.IncludeAll == nil {
		filters.IncludeAll = []sourcing.Keyword{}
	}
	if filters.IncludeAny == nil {
		filters.IncludeAny = []sourcing.Keyword{}
	}
	if filters.Exclude == nil {
		filters.Exclude = []sourcing.Keyword{}
	}
	for _, values := range []*[]string{&filters.Countries, &filters.States, &filters.CompanyTypes, &filters.CompanyTypeLabels, &filters.Industries, &filters.SizeBands, &filters.Purchase.Products, &filters.Purchase.HSCodes} {
		if *values == nil {
			*values = []string{}
		}
	}
	return filters
}

func applied(filters sourcing.Filters) ([]string, []string) {
	result := []string{"policy.status", "policy.identity", "policy.suppression", "policy.explicit_misuse"}
	unsupported := []string{}
	for _, item := range []struct {
		field  string
		active bool
	}{
		{"include_all", len(filters.IncludeAll) > 0}, {"include_any", len(filters.IncludeAny) > 0}, {"exclude", len(filters.Exclude) > 0},
		{"countries", len(filters.Countries) > 0}, {"states", len(filters.States) > 0}, {"company_types", len(filters.CompanyTypes) > 0},
		{"company_type_labels", len(filters.CompanyTypeLabels) > 0}, {"industries", len(filters.Industries) > 0}, {"size_bands", len(filters.SizeBands) > 0},
		{"purchase.from", filters.Purchase.From != ""}, {"purchase.to", filters.Purchase.To != ""},
		{"purchase.products", len(filters.Purchase.Products) > 0}, {"purchase.hs_codes", len(filters.Purchase.HSCodes) > 0},
		{"website", filters.Website != "any"}, {"public_email", filters.PublicEmail != "any"},
		{"min_evidence_completeness", filters.MinEvidenceCompleteness > 0},
	} {
		if item.active {
			result = append(result, item.field)
		}
	}
	if filters.Purchase.MinShipments > 0 {
		if filters.Purchase.From != "" || filters.Purchase.To != "" {
			unsupported = append(unsupported, "purchase.min_shipments_in_window")
		} else {
			result = append(result, "purchase.min_shipments")
		}
	}
	return result, unsupported
}

func scanRun(ctx context.Context, tx gdb.TX, input StartInput) (Run, []Hit, error) {
	strategy, err := frozenStrategy(tx, input)
	if err != nil {
		return Run{}, nil, err
	}
	id, err := randomHex(16)
	if err != nil {
		return Run{}, nil, err
	}
	now := time.Now().Unix()
	run := Run{ID: id, Version: 1, StrategyID: strategy.ID, StrategyVersion: strategy.Version, StrategyName: strategy.Name, Filters: input.Filters, Source: "imported_pool", Status: "completed", ScanCap: strategy.Config.MaxCompanies, Limit: input.Limit, PagesUsed: 1, CreatedAt: now, UpdatedAt: now}
	run.FiltersOverridden = encoded(input.Filters) != encoded(normalizeFilters(strategy.Config.Filters))
	run.Applied, run.Unsupported = applied(input.Filters)
	records, truncated, err := selectCompanies(tx, strategy.ID, run.ScanCap)
	if err != nil {
		return Run{}, nil, err
	}
	run.SourceTruncated = truncated
	if truncated {
		run.TruncationReason = "max_companies"
	}
	hits := []Hit{}
	size := 0
	for start := 0; start < len(records); start += 16 {
		end := start + 16
		if end > len(records) {
			end = len(records)
		}
		if err := hydrate(ctx, tx, records[start:end]); err != nil {
			return Run{}, nil, err
		}
		for _, record := range records[start:end] {
			if err := ctx.Err(); err != nil {
				return Run{}, nil, err
			}
			hit := evaluate(record, input.Filters, strategy.Config.RequiredFields)
			if hit.Classification == "matched" || hit.Classification == "unknown" {
				bytes := len(encoded(hit))
				if size+bytes > maxSnapshotBytes {
					run.SourceTruncated, run.TruncationReason = true, "snapshot_bytes"
					run.Counts.Scanned++
					run.Counts.Omitted++
					run.BudgetUsed.LocalRows = run.Counts.Scanned
					run.ResultPages = (len(hits) + input.Limit - 1) / input.Limit
					return run, hits, nil
				}
				size += bytes
				hits = append(hits, hit)
			}
			run.Counts.Scanned++
			switch hit.Classification {
			case "matched":
				run.Counts.Matched++
			case "unknown":
				run.Counts.Unknown++
			case "excluded":
				run.Counts.Excluded++
			default:
				run.Counts.Failed++
			}
		}
		// Do not retain all raw evidence/contact rows after this bounded chunk.
		for index := start; index < end; index++ {
			records[index].evidence = nil
			records[index].contacts = nil
		}
	}
	run.BudgetUsed.LocalRows = run.Counts.Scanned
	run.ResultPages = (len(hits) + input.Limit - 1) / input.Limit
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Classification == "matched" && hits[j].Classification != "matched" })
	return run, hits, nil
}

func saveRun(tx gdb.TX, run Run, hits []Hit, secret string) error {
	if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_search_runs(id,version,strategy_id,strategy_version,data,cursor_secret,created_at,updated_at) VALUES (?,?,?,?,CAST(? AS JSONB),?,?,?)`, run.ID, run.Version, run.StrategyID, run.StrategyVersion, encoded(run), secret, run.CreatedAt, run.UpdatedAt); err != nil {
		return err
	}
	for start := 0; start < len(hits); start += 100 {
		end := start + 100
		if end > len(hits) {
			end = len(hits)
		}
		values, args := []string{}, []any{}
		for index := start; index < end; index++ {
			values = append(values, `(?,?,CAST(? AS JSONB),?,?)`)
			args = append(args, run.ID, index, encoded(hits[index]), run.CreatedAt, run.UpdatedAt)
		}
		if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_search_hits(run_id,ordinal,data,created_at,updated_at) VALUES `+strings.Join(values, ","), args...); err != nil {
			return err
		}
	}
	return nil
}
