package sourcingai

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) alive(ctx context.Context, j job) error {
	if j.Input.Mode == "research" && !ResearchEnabled() {
		return ErrNotConfigured
	}
	if err := s.authorizeTarget(ctx, j.Principal, actionStart, j.Input.TargetChannel); err != nil {
		return err
	}
	row, err := s.DB.GetOne(ctx, `SELECT status,cancel_requested,worker_id FROM okwhip_sourcing_ai_runs WHERE id=?`, j.Run.ID)
	if err != nil {
		return ErrUnavailable
	}
	if row.IsEmpty() || row["cancel_requested"].Bool() || row["status"].String() != "running" || row["worker_id"].String() != j.WorkerID {
		return context.Canceled
	}
	strategy, err := s.DB.GetOne(ctx, `SELECT status FROM okwhip_sourcing_strategies WHERE id=?`, j.Run.StrategyID)
	if err != nil {
		return ErrUnavailable
	}
	if strategy.IsEmpty() || strategy["status"].String() != "active" {
		return ErrConflict
	}
	return nil
}
func (s *Store) budget(ctx context.Context, j job, update func(*Budget) error) (Budget, error) {
	return s.changeBudget(ctx, j, true, update)
}
func (s *Store) changeBudget(ctx context.Context, j job, active bool, update func(*Budget) error) (Budget, error) {
	var budget Budget
	if active {
		if err := s.alive(ctx, j); err != nil {
			return budget, err
		}
	}
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.GetOne(`SELECT budget,status,cancel_requested,worker_id FROM okwhip_sourcing_ai_runs WHERE id=? FOR UPDATE`, j.Run.ID)
		if err != nil {
			return err
		}
		if row.IsEmpty() || row["worker_id"].String() != j.WorkerID {
			return context.Canceled
		}
		if active && (row["cancel_requested"].Bool() || row["status"].String() != "running") {
			return context.Canceled
		}
		if !active && row["status"].String() != "running" && row["status"].String() != "cancelling" {
			return context.Canceled
		}
		if json.Unmarshal(row["budget"].Bytes(), &budget) != nil {
			return ErrUnavailable
		}
		if err := update(&budget); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE okwhip_sourcing_ai_runs SET budget=CAST(? AS JSONB),version=version+1,updated_at=? WHERE id=?`, encode(budget), time.Now().Unix(), j.Run.ID)
		return err
	})
	return budget, err
}
func (s *Store) reservePage(ctx context.Context, j job) error {
	_, err := s.budget(ctx, j, func(b *Budget) error {
		if b.Pages >= b.MaxPages {
			return ErrBudget
		}
		b.Pages++
		return nil
	})
	return err
}
func (s *Store) reserveHTTP(ctx context.Context, j job) error {
	_, err := s.budget(ctx, j, func(b *Budget) error {
		if b.HTTPRequests >= b.MaxHTTPRequests {
			return ErrBudget
		}
		b.HTTPRequests++
		return nil
	})
	return err
}
func (request modelRequest) reservation() int {
	raw, _ := json.Marshal(request.Messages)
	return len(raw) + request.MaxOutput + 1024
}
func (s *Store) reserveModel(ctx context.Context, j job, request modelRequest) (int, error) {
	reservation := request.reservation()
	_, err := s.budget(ctx, j, func(b *Budget) error {
		if b.UsageUncertain || b.ModelCalls >= b.MaxModelCalls || reservation > b.MaxTokens-b.ReservedTokens {
			return ErrBudget
		}
		b.ModelCalls++
		b.ReservedTokens += reservation
		return nil
	})
	return reservation, err
}
func accountedUsage(response modelResponse, reservation, outputLimit int) bool {
	return response.Input > 0 && response.Output > 0 && response.Output <= outputLimit &&
		response.Total == response.Input+response.Output && response.Total <= reservation && response.Total > 0
}

func (s *Store) settleModel(ctx context.Context, j job, reservation, outputLimit int, response modelResponse, callErr error) error {
	knownResponseError := errors.Is(callErr, ErrOutputTruncated) || errors.Is(callErr, ErrInvalid)
	invalid := (callErr != nil && !knownResponseError) || !accountedUsage(response, reservation, outputLimit)
	accountCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := s.changeBudget(accountCtx, j, false, func(b *Budget) error {
		if response.Input > 0 {
			b.ReportedInputTokens += response.Input
		}
		if response.Output > 0 {
			b.ReportedOutputTokens += response.Output
		}
		if response.Total > 0 {
			b.ReportedTotalTokens += response.Total
		}
		b.UsageUncertain = b.UsageUncertain || invalid
		return nil
	})
	if err != nil {
		return err
	}
	if invalid {
		return ErrUsage
	}
	return nil
}
func (s *Store) currentBudget(ctx context.Context, j job) (Budget, error) {
	row, err := s.DB.GetOne(ctx, `SELECT budget FROM okwhip_sourcing_ai_runs WHERE id=?`, j.Run.ID)
	var b Budget
	if err != nil || row.IsEmpty() || json.Unmarshal(row["budget"].Bytes(), &b) != nil {
		return b, ErrUnavailable
	}
	return b, nil
}
