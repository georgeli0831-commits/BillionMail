package sourcingsearch

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func discoveryJobRun(tx gdb.TX, job discoveryJob) (DiscoveryRun, error) {
	row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_discovery_runs WHERE id=? FOR UPDATE`, job.Run.ID)
	if err != nil {
		return DiscoveryRun{}, err
	}
	if row.IsEmpty() || row["status"].String() != "running" || row["worker_id"].String() != job.WorkerID || row["lease_until"].Int64() <= time.Now().Unix() {
		return DiscoveryRun{}, ErrConflict
	}
	return discoveryFromRow(row)
}

func (s *Store) markDiscoveryAttempt(ctx context.Context, job discoveryJob, deps discoveryDependencies) error {
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		run, err := discoveryJobRun(tx, job)
		if err != nil {
			return err
		}
		if err := deps.authorize(ctx, job.Principal, discoveryStartAction); err != nil {
			return err
		}
		if err := discoveryConfigured(deps.status()); err != nil {
			return err
		}
		if _, err := frozenStrategy(tx, StartInput{StrategyID: run.Input.StrategyID, StrategyVersion: run.Input.StrategyVersion}); err != nil {
			return err
		}
		if run.RequestsReserved != 1 || run.RequestsUsed != 0 || run.MaxQueries < 1 {
			return ErrConflict
		}
		// Commit the possibly-chargeable attempt BEFORE provider I/O. A crash
		// from this point on must consume this slot and must never auto-retry.
		run.RequestsUsed, run.ChargeUncertain = 1, true
		return writeDiscovery(tx, run, time.Now().Unix()+30)
	})
}

func boundedDiscoveryPage(page BravePage, count int) bool {
	if len(page.Results) > count || page.RequestsUsed < 0 || page.RequestsUsed > 1 || page.SkippedResults < 0 || page.NextOffset != nil && (*page.NextOffset < 1 || *page.NextOffset > 9) {
		return false
	}
	seen := map[string]bool{}
	for _, result := range page.Results {
		url, valid := cleanResultURL(result.URL)
		if !valid || url != result.URL || seen[url] || result.Title != clip(result.Title, 200) || result.Description != clip(result.Description, 500) {
			return false
		}
		seen[url] = true
	}
	return len(encoded(page)) <= 128*1024
}

func (s *Store) finishDiscovery(ctx context.Context, job discoveryJob, page BravePage, code string, deps discoveryDependencies) error {
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		run, err := discoveryJobRun(tx, job)
		if err != nil {
			return err
		}
		if code == "" {
			if err := deps.authorize(ctx, job.Principal, discoveryStartAction); err != nil {
				code = "FORBIDDEN"
			} else if err := discoveryConfigured(deps.status()); err != nil {
				code = discoveryErrorCode(err)
			} else if !boundedDiscoveryPage(page, run.Input.Count) {
				code = "PROVIDER_UNAVAILABLE"
			}
		}
		run.Status, run.ErrorCode = "completed", code
		run.Results = []BraveResult{}
		if code == "" {
			run.Results = page.Results
			run.MoreResultsAvailable, run.NextOffset = page.MoreResultsAvailable, page.NextOffset
			run.SkippedResults, run.QueryAltered = page.SkippedResults, page.QueryAltered
			run.ChargeUncertain = false
		} else {
			run.Status = "failed"
			if code == "INTERRUPTED" {
				run.Status = "interrupted"
			}
			run.ChargeUncertain = run.RequestsUsed > 0
		}
		return writeDiscovery(tx, run, 0)
	})
}
