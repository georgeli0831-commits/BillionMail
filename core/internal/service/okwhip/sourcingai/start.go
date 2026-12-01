package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func validateStart(input StartInput) error {
	if input.StrategyID <= 0 || input.StrategyVersion < 1 || len(input.CompanyIDs) < 1 || len(input.CompanyIDs) > 50 || input.Mode != "research" && input.Mode != "screen" || len(input.URLs) > 50 || input.TargetChannel != "" && input.TargetChannel != targetWhatsApp {
		return ErrInvalid
	}
	if input.Mode == "screen" && (input.SupplierName != "" || input.ModelID != "" || len(input.URLs) > 0) {
		return ErrInvalid
	}
	if sourcing.ValidateFilters(input.Filters) != nil {
		return ErrInvalid
	}
	seen := map[int64]bool{}
	for _, id := range input.CompanyIDs {
		if id <= 0 || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
	}
	seenURL := map[int64]bool{}
	for _, company := range input.URLs {
		if !seen[company.CompanyID] || seenURL[company.CompanyID] || len(company.URLs) > 3 {
			return ErrInvalid
		}
		seenURL[company.CompanyID] = true
		for _, raw := range company.URLs {
			u, err := url.Parse(raw)
			if err != nil || !bounded(raw, 1, 2048) || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(raw, "\\\r\n\t") {
				return ErrInvalid
			}
		}
	}
	if input.SupplierName != "" && !supplierNamePattern.MatchString(input.SupplierName) || !bounded(input.ModelID, 0, 200) {
		return ErrInvalid
	}
	return nil
}
func includes(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func (s *Store) Start(ctx context.Context, input StartInput, p authz.Principal, actor sourcing.Actor) (Run, error) {
	if err := s.authorizeTarget(ctx, p, actionStart, input.TargetChannel); err != nil {
		return Run{}, err
	}
	if err := validateStart(input); err != nil {
		return Run{}, err
	}
	strategy, err := sourcing.NewStore(s.DB).GetStrategy(ctx, input.StrategyID, input.StrategyVersion)
	if err != nil {
		return Run{}, err
	}
	if len(input.CompanyIDs) > strategy.Config.MaxCompanies {
		return Run{}, ErrBudget
	}
	if input.Mode == "research" && !includes(strategy.Config.AllowedSources, "web") {
		return Run{}, ErrInvalid
	}
	return s.mutate(ctx, "start", input, p, actor, func(ctx context.Context, tx gdb.TX) (Run, error) {
		if err := s.authorizeTarget(ctx, p, actionStart, input.TargetChannel); err != nil {
			return Run{}, err
		}
		execution := "rules_only"
		if input.Mode == "research" {
			if !ResearchEnabled() {
				return Run{}, ErrNotConfigured
			}
			if _, err := s.loadModel(input.SupplierName, input.ModelID); err != nil {
				return Run{}, err
			}
			if strategy.Config.MaxModelCalls < 1 || strategy.Config.MaxTokens < 1024 {
				return Run{}, ErrBudget
			}
			execution = "ai"
		}
		current, err := tx.GetOne(`SELECT status FROM okwhip_sourcing_strategies WHERE id=? FOR SHARE`, input.StrategyID)
		if err != nil {
			return Run{}, err
		}
		if current.IsEmpty() || current["status"].String() != "active" {
			return Run{}, ErrConflict
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(input.CompanyIDs)), ",")
		args := []any{input.StrategyID}
		for _, id := range input.CompanyIDs {
			args = append(args, id)
		}
		rows, err := tx.GetAll(`SELECT id,version,name,domain FROM okwhip_sourcing_companies WHERE strategy_id=? AND id IN (`+marks+`) ORDER BY id FOR SHARE`, args...)
		if err != nil {
			return Run{}, err
		}
		if len(rows) != len(input.CompanyIDs) {
			return Run{}, ErrNotFound
		}
		companies := []companySnapshot{}
		for _, row := range rows {
			companies = append(companies, companySnapshot{ID: row["id"].Int64(), Version: row["version"].Int(), Name: row["name"].String(), Domain: row["domain"].String()})
		}
		id, err := randomID()
		if err != nil {
			return Run{}, err
		}
		now := time.Now().Unix()
		// The stored run budget is the runtime authority: reservePage rejects
		// every page past it, whatever domains appear after the MCP pre-check.
		maxPages := strategy.Config.MaxPages
		if authz.IsAcquisitionClient(p.ClientID) && maxPages > authz.AcquisitionAIMaxPages {
			maxPages = authz.AcquisitionAIMaxPages
		}
		httpCap := maxPages * 16
		if httpCap > 1000 {
			httpCap = 1000
		}
		run := Run{ID: id, Version: 1, StrategyID: strategy.ID, StrategyVersion: strategy.Version, Filters: input.Filters, Mode: input.Mode, TargetChannel: input.TargetChannel, ExecutionMode: execution, SupplierName: input.SupplierName, ModelID: input.ModelID, Status: "queued", Total: len(companies), Budget: Budget{MaxPages: maxPages, MaxHTTPRequests: httpCap, MaxModelCalls: strategy.Config.MaxModelCalls, MaxTokens: strategy.Config.MaxTokens}, CreatedAt: now, UpdatedAt: now}
		_, err = tx.Exec(`INSERT INTO okwhip_sourcing_ai_runs(id,status,actor_id,actor_label,actor_source,principal,input,strategy,companies,data,budget,created_at,updated_at) VALUES(?,?,?,?,?,CAST(? AS JSONB),CAST(? AS JSONB),CAST(? AS JSONB),CAST(? AS JSONB),CAST(? AS JSONB),CAST(? AS JSONB),?,?)`, id, "queued", actor.ID, actor.Label, actor.Source, encode(p), encode(input), encode(strategy), encode(companies), encode(run), encode(run.Budget), now, now)
		if err != nil {
			return Run{}, err
		}
		_, err = customerbatch.RegisterTx(tx, customerbatch.Input{Family: "ai", Provider: run.SupplierName, Model: run.ModelID, Operation: run.Mode, OriginKind: "ai", OriginID: run.ID, StrategyID: run.StrategyID, Status: run.Status, StorageMode: "stored", Parameters: customerbatch.Parameters{Mode: run.Mode, TargetChannel: run.TargetChannel}, CreatedAt: now})
		if err != nil {
			return Run{}, err
		}
		return run, customerbatch.SyncAIStatsTx(tx, run.ID)
	})
}
