package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

var activeMu sync.Mutex
var activeJobs = map[string]context.CancelFunc{}

func cancelActive(id string) {
	activeMu.Lock()
	cancel := activeJobs[id]
	activeMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Store) read(ctx context.Context, id string, p authz.Principal, a authz.Action) (gdb.Record, Run, error) {
	if err := s.authorizeRun(ctx, p, a); err != nil {
		return nil, Run{}, err
	}
	if !runPattern.MatchString(id) {
		return nil, Run{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	row, err := s.DB.GetOne(ctx, `SELECT * FROM okwhip_sourcing_ai_runs WHERE id=?`, id)
	if err != nil {
		return nil, Run{}, ErrUnavailable
	}
	if row.IsEmpty() || !s.readAccess(ctx, row, p, a) {
		return nil, Run{}, ErrNotFound
	}
	run, err := runFromRow(row)
	if err == nil {
		err = s.authorizeTarget(ctx, p, a, run.TargetChannel)
	}
	if err != nil {
		return nil, Run{}, err
	}
	return row, run, err
}
func (s *Store) Get(ctx context.Context, id string, p authz.Principal) (Run, error) {
	_, run, err := s.read(ctx, id, p, actionGet)
	return run, err
}
func (s *Store) Result(ctx context.Context, id string, p authz.Principal) (Result, error) {
	_, run, err := s.read(ctx, id, p, actionResult)
	result := Result{Run: run, Companies: []CompanyResult{}}
	if err != nil {
		return result, err
	}
	rows, err := s.DB.GetAll(ctx, `SELECT data FROM okwhip_sourcing_ai_results WHERE run_id=? ORDER BY id LIMIT 50`, id)
	if err != nil {
		return result, ErrUnavailable
	}
	for _, row := range rows {
		var company CompanyResult
		if json.Unmarshal(row["data"].Bytes(), &company) != nil {
			return result, ErrUnavailable
		}
		result.Companies = append(result.Companies, company)
	}
	return result, nil
}
func (s *Store) Cancel(ctx context.Context, id string, version int, p authz.Principal, actor sourcing.Actor) (Run, error) {
	if err := s.authorizeRun(ctx, p, actionCancel); err != nil {
		return Run{}, err
	}
	if !runPattern.MatchString(id) || version < 1 {
		return Run{}, ErrInvalid
	}
	if _, _, err := s.read(ctx, id, p, actionCancel); err != nil {
		return Run{}, err
	}
	input := struct {
		ID      string
		Version int
	}{id, version}
	run, err := s.mutate(ctx, "cancel", input, p, actor, func(ctx context.Context, tx gdb.TX) (Run, error) {
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_ai_runs WHERE id=? FOR UPDATE`, id)
		if err != nil {
			return Run{}, err
		}
		if row.IsEmpty() || !access(row, p) {
			return Run{}, ErrNotFound
		}
		run, err := runFromRow(row)
		if err != nil {
			return Run{}, err
		}
		if err := s.authorizeTarget(ctx, p, actionCancel, run.TargetChannel); err != nil {
			return Run{}, err
		}
		if run.Version != version {
			return Run{}, ErrConflict
		}
		if run.Status != "queued" && run.Status != "running" && run.Status != "cancelling" {
			return run, nil
		}
		run.Version++
		run.UpdatedAt = time.Now().Unix()
		run.Status = "cancelling"
		if row["status"].String() == "queued" {
			run.Status = "cancelled"
		}
		_, err = tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET version=?,cancel_requested=TRUE,status=?,updated_at=? WHERE id=?`, run.Version, run.Status, run.UpdatedAt, id)
		return run, err
	})
	if err == nil {
		cancelActive(id)
	}
	return run, err
}
