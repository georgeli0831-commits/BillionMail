package agent

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const SearchDailyLimitEnv = "BILLIONMAIL_OKWHIP_MCP_SEARCH_DAILY_LIMIT"

var searchRequestPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

type SearchBudget struct {
	Configured bool   `json:"configured"`
	Limit      int    `json:"daily_limit"`
	Used       int    `json:"reserved_attempts"`
	Remaining  int    `json:"remaining_attempts"`
	ResetAt    int64  `json:"reset_at"`
	Unit       string `json:"unit"`
}

func searchDailyLimit() int {
	raw := os.Getenv(SearchDailyLimitEnv)
	limit, err := strconv.Atoi(raw)
	if err != nil || strconv.Itoa(limit) != raw || limit < 1 || limit > 100 {
		return 0
	}
	return limit
}

func (s *Store) SearchBudget(ctx context.Context, principal authz.Principal) (SearchBudget, error) {
	if err := s.ready(); err != nil {
		return SearchBudget{}, err
	}
	if authz.Authorize(ctx, s.DB, principal, authz.SourcingSearchConfigStatus) != nil && authz.Authorize(ctx, s.DB, principal, authz.SourcingSearchPreview) != nil {
		return SearchBudget{}, ErrForbidden
	}
	return s.searchBudgetAt(ctx, principal.ClientID, time.Now().Unix())
}

func (s *Store) searchBudgetAt(ctx context.Context, client string, now int64) (SearchBudget, error) {
	day := now - now%86400
	limit := searchDailyLimit()
	result := SearchBudget{Configured: limit > 0, Limit: limit, ResetAt: day + 86400, Unit: "local_client_attempt_reservations"}
	row, err := s.DB.GetOne(ctx, `SELECT request_count FROM okwhip_agent_search_daily WHERE client_id=? AND day_start=?`, client, day)
	if err != nil {
		return SearchBudget{}, ErrUnavailable
	}
	if !row.IsEmpty() {
		result.Used = row["request_count"].Int()
	}
	if limit > result.Used {
		result.Remaining = limit - result.Used
	}
	return result, nil
}

// ReserveSearchAttempt commits BEFORE any provider I/O. Reservations are not
// refunded: timeout, disconnect or process failure can leave billing uncertain.
// A request ID is a refusal key, never an automatic replay of paid work/results.
func (s *Store) ReserveSearchAttempt(ctx context.Context, principal authz.Principal, call Call, requestID, provider, inputHash string, parameters ...customerbatch.Parameters) error {
	return s.reserveSearchAt(ctx, principal, call, requestID, provider, inputHash, time.Now().Unix(), parameters...)
}

func (s *Store) reserveSearchAt(ctx context.Context, p authz.Principal, call Call, requestID, provider, inputHash string, now int64, parameters ...customerbatch.Parameters) error {
	if err := s.ready(); err != nil {
		return err
	}
	if !searchRequestPattern.MatchString(requestID) || !hashPattern.MatchString(inputHash) || call.ID <= 0 || call.TokenID != p.TokenID || call.ClientID != p.ClientID || call.Tool != string(authz.SourcingSearchPreview) || !searchProvider(provider) {
		return ErrInvalid
	}
	if authz.Authorize(ctx, s.DB, p, authz.SourcingSearchPreview) != nil {
		return ErrForbidden
	}
	limit := searchDailyLimit()
	if limit == 0 {
		return ErrUnavailable
	}
	day := now - now%86400
	var refusal error
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		live, err := tx.GetOne(`SELECT id FROM okwhip_agent_calls WHERE id=? AND client_id=? AND token_id=? AND tool=? AND status='started' FOR UPDATE`, call.ID, call.ClientID, call.TokenID, call.Tool)
		if err != nil || live.IsEmpty() {
			return ErrUnavailable
		}
		row, err := tx.GetOne(`INSERT INTO okwhip_agent_search_attempts(client_id,token_id,call_id,request_hash,input_hash,provider,day_start,status,created_at,updated_at) VALUES (?,?,?,?,?,?,?,'reserved',?,?) ON CONFLICT(client_id,request_hash) DO NOTHING RETURNING id`, p.ClientID, p.TokenID, call.ID, digest([]byte(requestID)), inputHash, provider, day, now, now)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			refusal = ErrConflict
			return nil
		}
		quota, err := tx.GetOne(`INSERT INTO okwhip_agent_search_daily(client_id,day_start,request_count,created_at,updated_at) VALUES (?,?,1,?,?) ON CONFLICT(client_id,day_start) DO UPDATE SET request_count=okwhip_agent_search_daily.request_count+1,updated_at=EXCLUDED.updated_at WHERE okwhip_agent_search_daily.request_count<? RETURNING request_count`, p.ClientID, day, now, now, limit)
		if err != nil {
			return err
		}
		if quota.IsEmpty() {
			refusal = ErrRateLimited
			_, err = tx.Exec(`UPDATE okwhip_agent_search_attempts SET status='budget_refused' WHERE id=?`, row["id"].Int64())
		}
		if err != nil {
			return err
		}
		params := customerbatch.Parameters{}
		if len(parameters) > 0 {
			params = parameters[0]
		}
		status := "running"
		if refusal != nil {
			status = "refused"
		}
		_, err = customerbatch.RegisterTx(tx, customerbatch.Input{Family: "search_engine", Provider: provider, Operation: "preview", OriginKind: "mcp_preview", OriginID: digest([]byte(p.ClientID + "\x00" + requestID)), Status: status, StorageMode: "ephemeral", Parameters: params, CreatedAt: now})
		return err
	})
	if err != nil {
		return safeStorage(err)
	}
	return refusal
}

func searchProvider(provider string) bool {
	switch provider {
	case "brave", "serper", "tavily", "exa", "hunter":
		return true
	}
	return false
}
