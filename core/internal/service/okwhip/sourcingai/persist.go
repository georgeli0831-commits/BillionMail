package sourcingai

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) saveResult(ctx context.Context, j job, result CompanyResult) error {
	result = compactResult(result)
	// 50 bounded summaries plus run metadata stay below the MCP 16MiB response
	// limit. Source evidence remains available on the separate company service.
	if len(encode(result)) > 256<<10 {
		return ErrInvalid
	}
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := s.authorizeTarget(ctx, j.Principal, actionStart, j.Input.TargetChannel); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_ai_runs WHERE id=? FOR UPDATE`, j.Run.ID)
		if err != nil {
			return err
		}
		if row.IsEmpty() || row["worker_id"].String() != j.WorkerID {
			return ErrConflict
		}
		run, err := runFromRow(row)
		if err != nil {
			return err
		}
		if row["cancel_requested"].Bool() {
			return context.Canceled
		}
		now := time.Now().Unix()
		if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_ai_results(run_id,company_id,data,created_at,updated_at) VALUES(?,?,CAST(? AS JSONB),?,?) ON CONFLICT(run_id,company_id) DO NOTHING`, j.Run.ID, result.CompanyID, encode(result), now, now); err != nil {
			return err
		}
		count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_ai_results WHERE run_id=?`, j.Run.ID)
		if err != nil {
			return err
		}
		run.Completed = int(count)
		_, err = tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET data=CAST(? AS JSONB),version=version+1,updated_at=? WHERE id=?`, encode(run), now, j.Run.ID)
		if err != nil {
			return err
		}
		return customerbatch.UpdateTx(tx, "ai", run.ID, run.Status, customerbatch.Counts{Results: run.Completed})
	})
}
func (s *Store) finish(ctx context.Context, j job, status, code string) error {
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_ai_runs WHERE id=? AND worker_id=? FOR UPDATE`, j.Run.ID, j.WorkerID)
		if err != nil {
			return err
		}
		run, err := runFromRow(row)
		if err != nil {
			return err
		}
		if row["status"].String() == "interrupted" {
			status, code = "interrupted", "INTERRUPTED"
		}
		run.Status = status
		run.ErrorCode = code
		_, err = tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET data=CAST(? AS JSONB),status=?,version=version+1,lease_until=0,updated_at=? WHERE id=?`, encode(run), status, time.Now().Unix(), j.Run.ID)
		if err != nil {
			return err
		}
		failed := 0
		if status != "completed" {
			failed = run.Total - run.Completed
			if failed < 0 {
				failed = 0
			}
		}
		return customerbatch.UpdateTx(tx, "ai", run.ID, status, customerbatch.Counts{Results: run.Completed, Failed: failed})
	})
}
func (s *Store) stepActor(j job, companyID int64, step string, input any) sourcing.Actor {
	actor := j.Actor
	actor.Label = "ai_job:" + j.Run.ID
	actor.Source = "ai_job"
	actor.Owner = false
	actor.IdempotencyKey = "ai:" + j.Run.ID + ":" + hash(struct {
		Company int64
		Step    string
	}{companyID, step})[:32]
	actor.AfterTx = func(ctx context.Context, tx gdb.TX, result any) error {
		if j.Input.Mode == "research" && !ResearchEnabled() {
			return ErrNotConfigured
		}
		if err := s.authorizeTarget(ctx, j.Principal, actionStart, j.Input.TargetChannel); err != nil {
			return err
		}
		strategy, err := tx.GetOne(`SELECT status FROM okwhip_sourcing_strategies WHERE id=? FOR SHARE`, j.Run.StrategyID)
		if err != nil {
			return err
		}
		if strategy.IsEmpty() || strategy["status"].String() != "active" {
			return ErrConflict
		}
		row, err := tx.GetOne(`SELECT status,cancel_requested,worker_id FROM okwhip_sourcing_ai_runs WHERE id=? FOR SHARE`, j.Run.ID)
		if err != nil {
			return err
		}
		if row.IsEmpty() || row["cancel_requested"].Bool() || row["status"].String() != "running" || row["worker_id"].String() != j.WorkerID {
			return context.Canceled
		}
		now := time.Now().Unix()
		data := map[string]any{"result_hash": hash(result)}
		_, err = tx.Exec(`INSERT INTO okwhip_sourcing_ai_steps(run_id,company_id,step,input_hash,status,safe_code,data,created_at,updated_at) VALUES(?,?,?,?,'success','',CAST(? AS JSONB),?,?) ON CONFLICT(run_id,company_id,step) DO NOTHING`, j.Run.ID, companyID, step, hash(input), encode(data), now, now)
		return err
	}
	return actor
}
func (s *Store) cacheUnchanged(ctx context.Context, j job, companyID int64, url, contentHash string) (bool, error) {
	row, err := s.DB.GetOne(ctx, `SELECT content_hash,context_hash,retrieved_at FROM okwhip_sourcing_ai_page_cache WHERE company_id=? AND url_hash=?`, companyID, hash(url))
	if err != nil {
		return false, err
	}
	return !row.IsEmpty() && row["content_hash"].String() == contentHash && row["context_hash"].String() == cacheContext(j) && row["retrieved_at"].Int64() > time.Now().Add(-24*time.Hour).Unix(), nil
}
func cacheContext(j job) string {
	return hash(struct {
		Strategy        int64
		Version         int
		Supplier, Model string
		Target          string `json:",omitempty"`
		Required        []string
	}{j.Strategy.ID, j.Strategy.Version, j.Input.SupplierName, j.Input.ModelID, j.Input.TargetChannel, requiredFields(j)})
}
func (s *Store) saveCache(ctx context.Context, j job, companyID int64, url, contentHash string, at int64) error {
	if err := s.authorizeTarget(ctx, j.Principal, actionStart, j.Input.TargetChannel); err != nil {
		return err
	}
	now := time.Now().Unix()
	_, err := s.DB.Exec(ctx, `INSERT INTO okwhip_sourcing_ai_page_cache(company_id,url_hash,content_hash,context_hash,retrieved_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(company_id,url_hash) DO UPDATE SET content_hash=EXCLUDED.content_hash,context_hash=EXCLUDED.context_hash,retrieved_at=EXCLUDED.retrieved_at,updated_at=EXCLUDED.updated_at`, companyID, hash(url), contentHash, cacheContext(j), at, now, now)
	return err
}
func decodeRun(raw []byte) (Run, error) {
	var run Run
	if json.Unmarshal(raw, &run) != nil {
		return run, ErrUnavailable
	}
	return run, nil
}
