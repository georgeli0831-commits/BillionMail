package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const discoveryStartAction authz.Action = "sourcing_search_discover"
const discoveryGetAction authz.Action = "sourcing_search_discovery_get"
const discoveryLockID int64 = 0x4f4b5533444953

type discoveryDependencies struct {
	status    func() BraveStatus
	search    func(context.Context, BraveQuery) (BravePage, error)
	authorize func(context.Context, authz.Principal, authz.Action) error
}

func (s *Store) discoveryDependencies() discoveryDependencies {
	return discoveryDependencies{
		status: func() BraveStatus { return NewBraveClient(BraveConfigFromEnv(), nil).Status() },
		search: func(ctx context.Context, q BraveQuery) (BravePage, error) {
			return NewBraveClient(BraveConfigFromEnv(), nil).Search(ctx, q)
		},
		authorize: func(ctx context.Context, p authz.Principal, a authz.Action) error {
			return authz.Authorize(ctx, s.DB, p, a)
		},
	}
}

func discoveryConfigured(status BraveStatus) error {
	if !status.Configured {
		return ErrNotConfigured
	}
	if !status.StorageRightsConfirmed {
		return ErrStorageRightsRequired
	}
	return nil
}

func discoveryQuery(input DiscoveryInput) (BraveQuery, []string, []string) {
	q := BraveQuery{Query: input.Query, Count: input.Count, Offset: input.Offset, SearchLang: input.SearchLang, UILang: input.UILang}
	applied, unsupported := []string{"query"}, []string{}
	if len(input.Filters.Countries) == 1 && countryFormat.MatchString(strings.ToUpper(input.Filters.Countries[0])) {
		q.Country = strings.ToUpper(input.Filters.Countries[0])
		applied = append(applied, "provider.country_hint")
	}
	if len(input.Filters.Countries) > 0 {
		// Localization does not implement the saved company-country filter.
		unsupported = append(unsupported, "countries")
	}
	active, other := appliedFilterFields(input.Filters)
	unsupported = append(unsupported, active...)
	unsupported = append(unsupported, other...)
	if input.SearchLang != "" {
		applied = append(applied, "provider.search_lang")
	}
	if input.UILang != "" {
		applied = append(applied, "provider.ui_lang")
	}
	return q, applied, unsupported
}

// Reuse the canonical inventory of active filters, omitting local policy and
// countries. Provider country is only a localization hint, not company proof.
func appliedFilterFields(filters sourcing.Filters) ([]string, []string) {
	active, unsupported := applied(filters)
	result := []string{}
	for _, field := range active {
		if !strings.HasPrefix(field, "policy.") && field != "countries" {
			result = append(result, field)
		}
	}
	return result, unsupported
}

func (s *Store) Discover(ctx context.Context, input DiscoveryInput, principal authz.Principal, actor sourcing.Actor) (DiscoveryRun, error) {
	return s.discover(ctx, input, principal, actor, s.discoveryDependencies())
}

func (s *Store) discover(ctx context.Context, input DiscoveryInput, p authz.Principal, actor sourcing.Actor, deps discoveryDependencies) (DiscoveryRun, error) {
	if err := s.ready(); err != nil {
		return DiscoveryRun{}, err
	}
	// Nothing is queued or persisted without a configured, rights-confirmed
	// provider. A status check is not a connectivity or account-balance check.
	if err := discoveryConfigured(deps.status()); err != nil {
		return DiscoveryRun{}, err
	}
	input.Filters = normalizeFilters(input.Filters)
	if err := validInput(StartInput{StrategyID: input.StrategyID, StrategyVersion: input.StrategyVersion, Filters: input.Filters, Limit: 1}, actor); err != nil {
		return DiscoveryRun{}, err
	}
	query, applied, unsupported := discoveryQuery(input)
	if !validBraveQuery(query) || actor.ID != p.AccountID || p.Channel == "mcp" && actor.AfterTx == nil {
		return DiscoveryRun{}, &sourcing.ValidationError{Message: "invalid bounded discovery or trusted actor"}
	}
	if err := deps.authorize(ctx, p, discoveryStartAction); err != nil {
		return DiscoveryRun{}, err
	}
	hash := digest(struct {
		Input                   DiscoveryInput
		Source, Channel, Client string
		Token                   int64
	}{input, actor.Source, p.Channel, p.ClientID, p.TokenID})
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var run DiscoveryRun
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, discoveryLockID); err != nil {
			return err
		}
		prior, err := tx.GetOne(`SELECT input_hash,run_id FROM okwhip_sourcing_discovery_audit WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !prior.IsEmpty() {
			if prior["input_hash"].String() != hash {
				return ErrConflict
			}
			row, err := tx.GetOne(`SELECT data,version,status,updated_at FROM okwhip_sourcing_discovery_runs WHERE id=? FOR SHARE`, prior["run_id"].String())
			if err != nil {
				return err
			}
			run, err = discoveryFromRow(row)
			if err != nil {
				return err
			}
		} else {
			strategy, err := frozenStrategy(tx, StartInput{StrategyID: input.StrategyID, StrategyVersion: input.StrategyVersion})
			if err != nil {
				return err
			}
			if strategy.Config.MaxQueries < 1 || !containsSource(strategy.Config.AllowedSources, "web") {
				return &sourcing.ValidationError{Message: "strategy does not allow external web discovery"}
			}
			id, err := randomHex(16)
			if err != nil {
				return err
			}
			now := time.Now().Unix()
			run = DiscoveryRun{ID: id, Version: 1, Provider: "brave", Status: "queued", Input: input, ProviderQuery: query, FiltersOverridden: encoded(input.Filters) != encoded(normalizeFilters(strategy.Config.Filters)), Applied: applied, Unsupported: unsupported, Results: []BraveResult{}, RequestsReserved: 1, MaxQueries: strategy.Config.MaxQueries, CreatedAt: now, UpdatedAt: now}
			if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_discovery_runs(id,status,actor_id,actor_label,actor_source,principal,input_hash,data,created_at,updated_at) VALUES (?,'queued',?,?,?,CAST(? AS JSONB),?,CAST(? AS JSONB),?,?)`, id, actor.ID, actor.Label, actor.Source, encoded(p), hash, encoded(run), now, now); err != nil {
				return err
			}
			if _, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "search_engine", Provider: run.Provider, Operation: "discovery", OriginKind: "discovery", OriginID: run.ID, StrategyID: input.StrategyID, Status: run.Status, StorageMode: "stored", Parameters: customerbatch.Parameters{Query: input.Query, SearchLang: input.SearchLang}, CreatedAt: now}); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO okwhip_sourcing_discovery_audit(actor_id,actor_label,source,idempotency_key,input_hash,run_id,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?)`, actor.ID, actor.Label, actor.Source, actor.IdempotencyKey, hash, id, now, now); err != nil {
				return err
			}
		}
		if err := deps.authorize(ctx, p, discoveryStartAction); err != nil {
			return err
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, run)
		}
		return nil
	})
	if err != nil {
		return DiscoveryRun{}, err
	}
	return run, nil
}

func discoveryFromRow(row gdb.Record) (DiscoveryRun, error) {
	var run DiscoveryRun
	if row.IsEmpty() {
		return run, ErrNotFound
	}
	if json.Unmarshal(row["data"].Bytes(), &run) != nil {
		return run, ErrDiscoveryUnavailable
	}
	run.Version, run.Status, run.UpdatedAt = row["version"].Int(), row["status"].String(), row["updated_at"].Int64()
	return run, nil
}

func containsSource(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func (s *Store) GetDiscovery(ctx context.Context, id string, p authz.Principal) (DiscoveryRun, error) {
	return s.getDiscoveryAuthorized(ctx, id, p, s.discoveryDependencies())
}

func (s *Store) getDiscoveryAuthorized(ctx context.Context, id string, p authz.Principal, deps discoveryDependencies) (DiscoveryRun, error) {
	if err := s.ready(); err != nil {
		return DiscoveryRun{}, err
	}
	if err := deps.authorize(ctx, p, discoveryGetAction); err != nil {
		return DiscoveryRun{}, err
	}
	// Withdrawal also gates historical results; they must not be exposed via
	// an old run after the provider-rights configuration is removed.
	if err := discoveryConfigured(deps.status()); err != nil {
		return DiscoveryRun{}, err
	}
	return s.getDiscovery(ctx, id)
}

func (s *Store) getDiscovery(ctx context.Context, id string) (DiscoveryRun, error) {
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return DiscoveryRun{}, &sourcing.ValidationError{Message: "invalid discovery id"}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := s.DB.GetOne(ctx, `SELECT data,version,status,updated_at FROM okwhip_sourcing_discovery_runs WHERE id=?`, id)
	if err != nil {
		return DiscoveryRun{}, ErrDiscoveryUnavailable
	}
	return discoveryFromRow(row)
}
