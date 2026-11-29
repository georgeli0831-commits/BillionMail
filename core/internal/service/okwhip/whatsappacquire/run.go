package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"sort"
	"strings"
	"time"
)

const maxSnapshotBytes = 8 * 1024 * 1024
const scanTimeout = 20 * time.Second
const acquireLockID int64 = 0x4f4b5732414351

func scanRun(ctx context.Context, tx gdb.TX, input StartInput, limit int) (Run, []Hit, error) {
	strategy, err := frozenStrategy(tx, input)
	if err != nil {
		return Run{}, nil, err
	}
	id, err := randomHex(16)
	if err != nil {
		return Run{}, nil, err
	}
	now := time.Now().Unix()
	run := Run{Run: sourcingsearch.Run{ID: id, Version: 1, StrategyID: strategy.ID, StrategyVersion: strategy.Version, StrategyName: strategy.Name, Filters: input.Filters, Source: "whatsapp_import_pool", Status: "completed", ScanCap: strategy.Config.MaxCompanies, Limit: limit, PagesUsed: 1, CreatedAt: now, UpdatedAt: now, Applied: []string{}, Unsupported: []string{}}, ChannelFilters: input.ChannelFilters}
	_, run.Applied, run.Unsupported, err = sourcingsearch.EvaluateWhatsAppCompany(sourcing.CompanyDetail{}, input.Filters, strategy.Config.RequiredFields)
	if err != nil {
		return Run{}, nil, err
	}
	run.FiltersOverridden = encoded(input.Filters) != encoded(normalize(StartInput{Filters: strategy.Config.Filters}).Filters)
	for _, item := range []struct{ field, value string }{{"availability", input.ChannelFilters.Availability}, {"provenance", input.ChannelFilters.Provenance}, {"identity", input.ChannelFilters.Identity}, {"followup", input.ChannelFilters.Followup}} {
		if item.value != "any" {
			run.Applied = append(run.Applied, "channel."+item.field)
		}
	}
	records, truncated, err := selectCompanies(tx, strategy.ID, run.ScanCap)
	if err != nil {
		return Run{}, nil, err
	}
	run.SourceTruncated = truncated
	if truncated {
		run.TruncationReason = "max_companies"
	}
	hits, size := []Hit{}, 0
	for start := 0; start < len(records); start += 16 {
		end := start + 16
		if end > len(records) {
			end = len(records)
		}
		if err := hydrate(ctx, tx, records[start:end]); err != nil {
			return Run{}, nil, err
		}
		for index := start; index < end; index++ {
			if err := ctx.Err(); err != nil {
				return Run{}, nil, err
			}
			record := records[index]
			base, _, _, err := sourcingsearch.EvaluateWhatsAppCompany(record.detail, input.Filters, strategy.Config.RequiredFields)
			if err != nil {
				return Run{}, nil, err
			}
			if len(record.detail.Evidence) > channelcontact.MaxEvidence {
				base = incompleteEvidence(base)
			}
			hit := Hit{Hit: base, ChannelContacts: extractContacts(record), Identities: []Identity{}}
			hit.Identities, hit.IdentitiesTotal, hit.Followup, err = workspace(tx, record.detail.Company.ID, now)
			if err != nil {
				return Run{}, nil, err
			}
			hit = applyChannel(hit, input.ChannelFilters, len(record.detail.Evidence) > channelcontact.MaxEvidence)
			run.Counts.Scanned++
			if hit.Classification == "matched" || hit.Classification == "unknown" {
				bytes := len(encoded(hit))
				// Reserve room for run/filter metadata and count digit growth.
				if size+bytes > maxSnapshotBytes-64*1024 {
					run.SourceTruncated = true
					run.TruncationReason = "snapshot_bytes"
					run.Counts.Omitted++
					return finish(run, hits, limit), hits, nil
				}
				size += bytes
				hits = append(hits, hit)
			}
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
		for index := start; index < end; index++ {
			records[index].detail.Evidence = nil
			records[index].detail.Contacts = nil
			records[index].detail.ImportBatches = nil
		}
	}
	return finish(run, hits, limit), hits, nil
}
func finish(run Run, hits []Hit, limit int) Run {
	run.BudgetUsed.LocalRows = run.Counts.Scanned
	run.ResultPages = (len(hits) + limit - 1) / limit
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Classification == "matched" && hits[j].Classification != "matched" })
	return run
}
func saveRun(tx gdb.TX, run Run, hits []Hit, secret string) error {
	size := len(encoded(run))
	for _, hit := range hits {
		size += len(encoded(hit))
	}
	if size > maxSnapshotBytes {
		return invalid("acquisition snapshot exceeds byte budget")
	}
	if _, err := tx.Exec(`INSERT INTO okwhip_whatsapp_acquire_runs(id,version,strategy_id,strategy_version,data,cursor_secret,created_at,updated_at) VALUES (?,?,?,?,CAST(? AS JSONB),?,?,?)`, run.ID, run.Version, run.StrategyID, run.StrategyVersion, encoded(run), secret, run.CreatedAt, run.UpdatedAt); err != nil {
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
		if _, err := tx.Exec(`INSERT INTO okwhip_whatsapp_acquire_hits(run_id,ordinal,data,created_at,updated_at) VALUES `+strings.Join(values, ","), args...); err != nil {
			return err
		}
	}
	return nil
}
