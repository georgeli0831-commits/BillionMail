package sourcing

import (
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

// EnsureCustomsStrategy is explicit and owner-only. Its separate isolated
// contact group is a future approval target, never marketing consent.
func (s *Store) EnsureCustomsStrategy(ctx context.Context, confirmed bool, actor Actor) (Strategy, error) {
	if !actor.Owner || !confirmed {
		return Strategy{}, ErrApproval
	}
	return mutate(ctx, s, "customs_default", struct{ Confirmed bool }{confirmed}, actor, func(ctx context.Context, tx gdb.TX) (Strategy, error) {
		row, err := tx.GetOne(`SELECT strategy_id FROM okwhip_sourcing_import_defaults WHERE id='customs'`)
		if err != nil {
			return Strategy{}, err
		}
		if !row.IsEmpty() {
			current, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_strategies WHERE id=?`, row["strategy_id"].Int64())
			if err != nil {
				return Strategy{}, err
			}
			strategy, err := strategyFromRow(current)
			if err != nil {
				return Strategy{}, err
			}
			if strategy.Status != "active" {
				return Strategy{}, ErrConflict
			}
			return strategy, nil
		}
		now := time.Now().Unix()
		group, err := tx.GetOne(`INSERT INTO bm_contact_groups(name) VALUES (?) RETURNING id`, "海关客户开发 · 候选审批专用")
		if err != nil {
			return Strategy{}, err
		}
		config := normalizeConfig(StrategyConfig{GroupID: group["id"].Int64(), AllowedSources: []string{"customs", "open_data", "trade_show", "directory", "vendor", "manual", "web"}, RequiredFields: []string{"company_type", "entity_role", "email"}, ReviewMode: "owner", MaxCompanies: 1000, MaxQueries: 20, MaxPages: 20, MaxModelCalls: 20, MaxTokens: 100000, Filters: Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}})
		if err := ValidateConfigInput("默认海关客户开发", config); err != nil {
			return Strategy{}, err
		}
		current, err := tx.GetOne(`INSERT INTO okwhip_sourcing_strategies(name,status,config,created_at,updated_at) VALUES(?,'active',CAST(? AS JSONB),?,?) RETURNING *`, "默认海关客户开发", marshal(config), now, now)
		if err != nil {
			return Strategy{}, err
		}
		strategy, err := strategyFromRow(current)
		if err != nil {
			return strategy, err
		}
		if err = versionStrategy(tx, strategy); err != nil {
			return Strategy{}, err
		}
		_, err = tx.Exec(`INSERT INTO okwhip_sourcing_import_defaults(id,strategy_id,created_at,updated_at) VALUES('customs',?,?,?)`, strategy.ID, now, now)
		return strategy, err
	})
}
