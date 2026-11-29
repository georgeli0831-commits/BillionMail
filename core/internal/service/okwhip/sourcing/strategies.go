package sourcing

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func strategyFromRow(row gdb.Record) (Strategy, error) {
	if row.IsEmpty() {
		return Strategy{}, ErrNotFound
	}
	strategy := Strategy{ID: row["id"].Int64(), Version: row["version"].Int(), Name: row["name"].String(), Status: row["status"].String(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
	err := json.Unmarshal(row["config"].Bytes(), &strategy.Config)
	return strategy, err
}

func strategyTx(tx gdb.TX, id int64, version int) (Strategy, error) {
	row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_strategies WHERE id=? FOR SHARE`, id)
	if err != nil {
		return Strategy{}, err
	}
	strategy, err := strategyFromRow(row)
	if err != nil {
		return strategy, err
	}
	if version < 1 || strategy.Version != version || strategy.Status != "active" {
		return Strategy{}, ErrConflict
	}
	return strategy, nil
}

func (s *Store) ListStrategies(ctx context.Context, limit, offset int) (StrategyPage, error) {
	page := StrategyPage{List: []Strategy{}}
	if err := s.ready(); err != nil {
		return page, err
	}
	if err := validPage(limit, offset); err != nil {
		return page, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_sourcing_strategies ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		strategy, err := strategyFromRow(row)
		if err != nil {
			return page, err
		}
		page.List = append(page.List, strategy)
	}
	page.Total, err = s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_strategies`)
	return page, err
}

func (s *Store) GetStrategy(ctx context.Context, id int64, version int) (Strategy, error) {
	if err := s.ready(); err != nil {
		return Strategy{}, err
	}
	if id <= 0 || version < 0 {
		return Strategy{}, invalid("invalid strategy id or version")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var row gdb.Record
	var err error
	if version == 0 {
		row, err = s.DB.GetOne(ctx, `SELECT * FROM okwhip_sourcing_strategies WHERE id=?`, id)
	} else {
		row, err = s.DB.GetOne(ctx, `SELECT strategy_id AS id,version,name,status,config,created_at,updated_at FROM okwhip_sourcing_strategy_versions WHERE strategy_id=? AND version=?`, id, version)
	}
	if err != nil {
		return Strategy{}, err
	}
	return strategyFromRow(row)
}

func versionStrategy(tx gdb.TX, strategy Strategy) error {
	_, err := tx.Exec(`INSERT INTO okwhip_sourcing_strategy_versions(strategy_id,version,name,status,config,created_at,updated_at) VALUES (?,?,?,?,CAST(? AS JSONB),?,?)`, strategy.ID, strategy.Version, strategy.Name, strategy.Status, marshal(strategy.Config), strategy.CreatedAt, strategy.UpdatedAt)
	return err
}

func (s *Store) CreateStrategy(ctx context.Context, name string, config StrategyConfig, actor Actor) (Strategy, error) {
	config = normalizeConfig(config)
	if err := ValidateConfigInput(name, config); err != nil {
		return Strategy{}, err
	}
	input := struct {
		Name   string
		Config StrategyConfig
	}{name, config}
	return mutate(ctx, s, "strategy_create", input, actor, func(ctx context.Context, tx gdb.TX) (Strategy, error) {
		if err := existingGroup(ctx, tx, config.GroupID); err != nil {
			return Strategy{}, err
		}
		now := time.Now().Unix()
		row, err := tx.GetOne(`INSERT INTO okwhip_sourcing_strategies(name,status,config,created_at,updated_at) VALUES (?,'active',CAST(? AS JSONB),?,?) RETURNING *`, name, marshal(config), now, now)
		if err != nil {
			return Strategy{}, err
		}
		strategy, err := strategyFromRow(row)
		if err != nil {
			return strategy, err
		}
		return strategy, versionStrategy(tx, strategy)
	})
}

func (s *Store) UpdateStrategy(ctx context.Context, id int64, expectedVersion int, name string, config StrategyConfig, status string, actor Actor) (Strategy, error) {
	config = normalizeConfig(config)
	if err := ValidateConfigInput(name, config); err != nil {
		return Strategy{}, err
	}
	if id <= 0 || expectedVersion < 1 || !oneOf(status, "active", "archived") {
		return Strategy{}, invalid("invalid strategy update")
	}
	input := struct {
		ID      int64
		Version int
		Name    string
		Config  StrategyConfig
		Status  string
	}{id, expectedVersion, name, config, status}
	return mutate(ctx, s, "strategy_update", input, actor, func(ctx context.Context, tx gdb.TX) (Strategy, error) {
		if err := existingGroup(ctx, tx, config.GroupID); err != nil {
			return Strategy{}, err
		}
		row, err := tx.GetOne(`UPDATE okwhip_sourcing_strategies SET version=version+1,name=?,status=?,config=CAST(? AS JSONB),updated_at=? WHERE id=? AND version=? RETURNING *`, name, status, marshal(config), time.Now().Unix(), id, expectedVersion)
		if err != nil {
			return Strategy{}, err
		}
		if row.IsEmpty() {
			return Strategy{}, ErrConflict
		}
		strategy, err := strategyFromRow(row)
		if err != nil {
			return strategy, err
		}
		return strategy, versionStrategy(tx, strategy)
	})
}
