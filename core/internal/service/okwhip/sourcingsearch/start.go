package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func validInput(input StartInput, actor sourcing.Actor) error {
	if input.StrategyID <= 0 || input.StrategyVersion < 1 || input.Limit < 1 || input.Limit > 50 || actor.ID <= 0 || len(actor.Label) < 1 || len(actor.Label) > 384 || len(actor.Source) < 1 || len(actor.Source) > 96 || len(actor.IdempotencyKey) < 8 || len(actor.IdempotencyKey) > 128 || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return &sourcing.ValidationError{Message: "invalid search strategy, pagination or trusted actor"}
	}
	return sourcing.ValidateFilters(input.Filters)
}

func (s *Store) Start(ctx context.Context, input StartInput, actor sourcing.Actor) (Page, error) {
	if err := s.ready(); err != nil {
		return Page{}, err
	}
	input.Filters = normalizeFilters(input.Filters)
	if err := validInput(input, actor); err != nil {
		return Page{}, err
	}
	inputHash := digest(struct {
		Input  StartInput
		Source string
	}{input, actor.Source})
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var result Page
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, searchLockID); err != nil {
			return err
		}
		prior, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_sourcing_search_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !prior.IsEmpty() {
			if prior["input_hash"].String() != inputHash {
				return ErrConflict
			}
			if err := json.Unmarshal(prior["result"].Bytes(), &result); err != nil {
				return err
			}
		} else {
			run, hits, err := scanRun(ctx, tx, input)
			if err != nil {
				return err
			}
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].Classification == "matched" && hits[j].Classification != "matched" })
			secret, err := randomHex(32)
			if err != nil {
				return err
			}
			if err := saveRun(tx, run, hits, secret); err != nil {
				return err
			}
			if _, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "search_engine", Provider: "imported_pool", Operation: "local_filter", OriginKind: "local_filter", OriginID: run.ID, StrategyID: run.StrategyID, Status: run.Status, StorageMode: "stored", CreatedAt: run.CreatedAt}); err != nil {
				return err
			}
			if err := customerbatch.UpdateTx(tx, "local_filter", run.ID, run.Status, customerbatch.Counts{Results: run.Counts.Matched, Review: run.Counts.Unknown, Failed: run.Counts.Failed}); err != nil {
				return err
			}
			result = pageOf(run, hits, 0, input.Limit, secret)
			now := time.Now().Unix()
			_, err = tx.Exec(`INSERT INTO okwhip_sourcing_search_audit(actor_id,actor_label,source,idempotency_key,input_hash,result,created_at,updated_at) VALUES (?,?,?,?,?,CAST(? AS JSONB),?,?)`, actor.ID, actor.Label, actor.Source, actor.IdempotencyKey, inputHash, encoded(result), now, now)
			if err != nil {
				return err
			}
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, result)
		}
		return nil
	})
	if err != nil {
		return Page{}, err
	}
	return result, nil
}
