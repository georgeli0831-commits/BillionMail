package sourcingai

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type Runtime struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// StartRuntime uses one worker per process. It never resumes a crashed running
// job: expired leases become interrupted and need a new explicit start.
func StartRuntime(ctx context.Context, store *Store) (*Runtime, error) {
	if !Enabled() {
		return &Runtime{}, nil
	}
	if err := store.ready(); err != nil {
		return nil, err
	}
	child, cancel := context.WithCancel(ctx)
	runtime := &Runtime{cancel: cancel, done: make(chan struct{})}
	go func() { defer close(runtime.done); store.loop(child) }()
	return runtime, nil
}
func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil || r.cancel == nil {
		return nil
	}
	r.once.Do(r.cancel)
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *Store) loop(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		j, err := s.claim(ctx)
		if err == nil {
			s.process(ctx, j)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Store) claim(ctx context.Context) (job, error) {
	var j job
	found := false
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		now := time.Now().Unix()
		if _, err := tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET status='interrupted',version=version+1,updated_at=?,data=jsonb_set(data,'{error_code}','"INTERRUPTED"'::jsonb) WHERE status IN ('running','cancelling') AND lease_until<?`, now, now); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_ai_runs WHERE status='queued' AND cancel_requested=FALSE ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return nil
		}
		found = true
		j.Run, err = runFromRow(row)
		if err != nil {
			return err
		}
		if json.Unmarshal(row["input"].Bytes(), &j.Input) != nil || json.Unmarshal(row["strategy"].Bytes(), &j.Strategy) != nil || json.Unmarshal(row["companies"].Bytes(), &j.Companies) != nil || json.Unmarshal(row["principal"].Bytes(), &j.Principal) != nil {
			return ErrUnavailable
		}
		j.Actor.ID = row["actor_id"].Int64()
		j.Actor.Label = row["actor_label"].String()
		j.Actor.Source = "ai_job"
		j.WorkerID, err = randomID()
		if err != nil {
			return err
		}
		j.Run.Status = "running"
		j.Run.Version++
		_, err = tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET status='running',version=version+1,worker_id=?,lease_until=?,updated_at=? WHERE id=?`, j.WorkerID, now+30, now, j.Run.ID)
		return err
	})
	if err == nil && !found {
		return job{}, ErrNotFound
	}
	return j, err
}
func (s *Store) process(parent context.Context, j job) {
	ctx, cancelCause := context.WithCancelCause(parent)
	cancel := func() { cancelCause(context.Canceled) }
	activeMu.Lock()
	activeJobs[j.Run.ID] = cancel
	activeMu.Unlock()
	defer func() { cancel(); activeMu.Lock(); delete(activeJobs, j.Run.ID); activeMu.Unlock() }()
	monitorDone := make(chan struct{})
	go func() { defer close(monitorDone); s.monitor(ctx, cancelCause, j) }()
	status, code := "success", ""
	var reason OutputErrorReason
	for _, company := range j.Companies {
		if err := s.alive(ctx, j); err != nil {
			status, code = "failed", safeCode(err)
			reason = outputErrorReason(err)
			break
		}
		result, err := s.researchCompany(ctx, j, company)
		if err != nil {
			result.Status = "failed"
			result.ErrorCode = safeCode(err)
			result.OutputErrorReason = outputErrorReason(err)
			status, code = "partial", result.ErrorCode
			reason = result.OutputErrorReason
		} else if result.Status == "partial" || len(result.OutputWarnings) > 0 || result.ErrorCode == modelNoUsableFindings {
			if status == "success" || code == modelOutputPartial || code == modelNoUsableFindings {
				status, code = "partial", result.ErrorCode
				reason = result.OutputErrorReason
			}
		}
		if persistErr := s.saveResult(ctx, j, result); persistErr != nil {
			status, code = "failed", safeCode(persistErr)
			reason = outputErrorReason(persistErr)
			break
		}
		if err != nil && (errors.Is(err, ErrBudget) || errors.Is(err, ErrUsage) || ctx.Err() != nil) {
			break
		}
	}
	if ctx.Err() != nil && parent.Err() == nil {
		status, code = "failed", safeCode(context.Cause(ctx))
		reason = outputErrorReason(context.Cause(ctx))
	}
	cancel()
	<-monitorDone
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer finishCancel()
	row, err := s.DB.GetOne(finishCtx, `SELECT cancel_requested FROM okwhip_sourcing_ai_runs WHERE id=?`, j.Run.ID)
	if err == nil && row["cancel_requested"].Bool() {
		status, code = "cancelled", "CANCELLED"
		reason = ""
	} else if parent.Err() != nil {
		status, code = "interrupted", "INTERRUPTED"
		reason = ""
	}
	_ = s.finish(finishCtx, j, status, code, reason)
}
func (s *Store) monitor(ctx context.Context, cancel context.CancelCauseFunc, j job) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			checkCtx, stop := context.WithTimeout(ctx, 3*time.Second)
			if err := s.alive(checkCtx, j); err != nil {
				stop()
				cancel(err)
				return
			}
			_, err := s.DB.Exec(checkCtx, `UPDATE okwhip_sourcing_ai_runs SET lease_until=? WHERE id=? AND worker_id=? AND status='running'`, time.Now().Unix()+30, j.Run.ID, j.WorkerID)
			stop()
			if err != nil {
				cancel(ErrUnavailable)
				return
			}
		}
	}
}
