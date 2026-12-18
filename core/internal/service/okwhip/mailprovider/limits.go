package mailprovider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const (
	apiRateLimit = "rate_limit_exceeded"
	dailyLimit   = "daily_quota_exceeded"
	monthlyLimit = "monthly_quota_exceeded"
	brokerLimit  = "broker_concurrency_limited"
)

// LimitError reports a provider refusal or a standing campaign cooldown.
// RetryAt is the earliest next attempt, rather than a receipt for any send.
type LimitError struct {
	Kind    string
	RetryAt time.Time
}

func (e *LimitError) Error() string {
	return "HTTPS 邮件服务达到发送限制，下次可尝试时间为 " + e.RetryAt.UTC().Format(time.RFC3339)
}

func IsLimit(err error) bool {
	var limit *LimitError
	return errors.As(err, &limit)
}

func knownLimit(kind string) bool {
	return kind == apiRateLimit || kind == dailyLimit || kind == monthlyLimit || kind == brokerLimit
}

// Resend publishes three limit error names and uses 409 for idempotency
// overlap. Unrecognized 429 responses leave the attempt uncertain.
func responseLimit(header http.Header, body []byte, now time.Time) *LimitError {
	var response struct {
		Name string `json:"name"`
		Err  struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil {
		return nil
	}
	if response.Name == "" && response.Err.Type == "local_broker" && response.Err.Message == "LOCAL_CONCURRENCY_LIMIT" {
		response.Name = brokerLimit
	}
	if !knownLimit(response.Name) {
		return nil
	}
	now = now.UTC()
	retry := now.Add(5 * time.Second)
	switch response.Name {
	case dailyLimit:
		retry = now.Truncate(24 * time.Hour).Add(24 * time.Hour)
	case monthlyLimit:
		retry = time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	case apiRateLimit:
		// Match the provider's documented integer header, and honor HTTP-date.
		// Resend also provides the duration of its rate window separately.
		if reset, err := strconv.Atoi(header.Get("Ratelimit-Reset")); err == nil && reset > 5 && reset <= 86400 {
			retry = now.Add(time.Duration(reset) * time.Second)
		}
	}
	if raw := header.Get("Retry-After"); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 && seconds <= 2678400 {
			retry = maxTime(retry, now.Add(time.Duration(seconds)*time.Second))
		} else if until, err := http.ParseTime(raw); err == nil && !until.After(now.AddDate(0, 2, 0)) {
			retry = maxTime(retry, until)
		}
	}
	return &LimitError{Kind: response.Name, RetryAt: retry.Add(time.Second - time.Nanosecond).Truncate(time.Second)}
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

const campaignLimitSchema = `CREATE TABLE IF NOT EXISTS okwhip_mail_campaign_limit (
 singleton BOOLEAN PRIMARY KEY CHECK(singleton), kind TEXT NOT NULL
 CHECK(kind IN ('rate_limit_exceeded','daily_quota_exceeded','monthly_quota_exceeded','broker_concurrency_limited')),
 retry_at BIGINT NOT NULL)`

const campaignLimitLock = int64(0x4f4b57425052)
const providerCooldownQuery = `SELECT kind,retry_at FROM okwhip_mail_campaign_limit WHERE singleton=TRUE AND retry_at>?`

const campaignQuotaSchema = `CREATE TABLE IF NOT EXISTS okwhip_mail_campaign_quota (
 period TEXT PRIMARY KEY CHECK(period IN ('daily','monthly')),
 window_start BIGINT NOT NULL, used INTEGER NOT NULL CHECK(used>=0))`

const (
	// Managed campaigns use the same ceiling for local reservations and
	// observed team usage. Generic HTTPS mail still only honors 429s.
	ManagedCampaignDailyLimit   = 50
	ManagedCampaignMonthlyLimit = 2800
)

const campaignLimitQuery = `SELECT kind,retry_at FROM (
 SELECT kind,retry_at,0 AS priority FROM okwhip_mail_campaign_limit WHERE singleton=TRUE AND retry_at>?
 UNION ALL
 SELECT 'daily_quota_reserved',CAST(? AS BIGINT),1 FROM okwhip_mail_campaign_quota
 WHERE period='daily' AND window_start=? AND used>=?
 UNION ALL
 SELECT 'monthly_quota_reserved',CAST(? AS BIGINT),1 FROM okwhip_mail_campaign_quota
 WHERE period='monthly' AND window_start=? AND used>=?
 ) AS holds ORDER BY retry_at DESC,priority LIMIT 1`

// CampaignProviderCooldown applies a reported 429 to every HTTPS campaign.
func CampaignProviderCooldown(ctx context.Context, db gdb.DB) error {
	if db == nil {
		return notStarted(ErrStorage)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := db.GetOne(ctx, providerCooldownQuery, ledgerNow().Unix())
	return campaignLimitFromRow(row, err)
}

// CampaignLimit applies the shared provider cooldown and the additional
// usage reserve for managed marketing campaigns.
func CampaignLimit(ctx context.Context, db gdb.DB) error {
	if db == nil {
		return notStarted(ErrStorage)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := db.GetOne(ctx, campaignLimitQuery, campaignLimitArgs(ledgerNow())...)
	return campaignLimitFromRow(row, err)
}

// CheckCampaignLimitTx serializes campaign admission or explicit resume with a
// newly reported cooldown. Call it after acquiring any recipient policy locks.
func CheckCampaignLimitTx(ctx context.Context, tx gdb.TX) error {
	if err := lockCampaignLimit(ctx, tx); err != nil {
		return notStarted(ErrStorage)
	}
	row, err := tx.Ctx(ctx).GetOne(campaignLimitQuery, campaignLimitArgs(ledgerNow())...)
	return campaignLimitFromRow(row, err)
}

// UTCQuotaWindows returns the reset boundaries shared by local and provider usage.
func UTCQuotaWindows(now time.Time) (day, month time.Time) {
	now = now.UTC()
	day = now.Truncate(24 * time.Hour)
	month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return day, month
}

func campaignLimitArgs(now time.Time) []any {
	day, month := UTCQuotaWindows(now)
	return []any{now.Unix(), day.AddDate(0, 0, 1).Unix(), day.Unix(), ManagedCampaignDailyLimit,
		month.AddDate(0, 1, 0).Unix(), month.Unix(), ManagedCampaignMonthlyLimit}
}

// ObserveCampaignQuota records provider-reported usage, if the authenticated
// mail response carried it. A lower or delayed response cannot undo the high
// water mark for that period. Missing headers make neither a claim of usage
// nor a claim of available capacity.
func ObserveCampaignQuota(ctx context.Context, db gdb.DB, headers http.Header) error {
	daily, hasDaily := usedQuotaHeader(headers, "X-Resend-Daily-Quota")
	monthly, hasMonthly := usedQuotaHeader(headers, "X-Resend-Monthly-Quota")
	if !hasDaily && !hasMonthly {
		return nil
	}
	if db == nil {
		return ErrStorage
	}
	day, month := UTCQuotaWindows(ledgerNow())
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := lockCampaignLimit(ctx, tx); err != nil {
			return err
		}
		if hasDaily {
			if err := observeQuotaPeriod(ctx, tx, "daily", day, daily); err != nil {
				return err
			}
		}
		if hasMonthly {
			return observeQuotaPeriod(ctx, tx, "monthly", month, monthly)
		}
		return nil
	})
	if err != nil {
		return ErrStorage
	}
	return nil
}

func usedQuotaHeader(headers http.Header, name string) (int, bool) {
	values := headers.Values(name)
	if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 9 {
		return 0, false
	}
	for _, char := range values[0] {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	used, err := strconv.Atoi(values[0])
	return used, err == nil
}

func observeQuotaPeriod(ctx context.Context, tx gdb.TX, period string, window time.Time, used int) error {
	_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_campaign_quota AS quota(period,window_start,used) VALUES (?,?,?)
 ON CONFLICT(period) DO UPDATE SET window_start=EXCLUDED.window_start,
 used=CASE WHEN quota.window_start=EXCLUDED.window_start THEN GREATEST(quota.used,EXCLUDED.used) ELSE EXCLUDED.used END
 WHERE quota.window_start<=EXCLUDED.window_start`, period, window.Unix(), used)
	return err
}

func campaignLimitFromRow(row gdb.Record, err error) error {
	if err != nil {
		return notStarted(ErrStorage)
	}
	if row.IsEmpty() {
		return nil
	}
	return &LimitError{Kind: row["kind"].String(), RetryAt: time.Unix(row["retry_at"].Int64(), 0)}
}

func lockCampaignLimit(ctx context.Context, tx gdb.TX) error {
	_, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", campaignLimitLock)
	return err
}

func persistCampaignLimit(db gdb.DB, key string, attempt int, idempotencyKey string, limit *LimitError, replay bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := lockCampaignLimit(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO okwhip_mail_campaign_limit(singleton,kind,retry_at) VALUES (TRUE,?,?)
 ON CONFLICT(singleton) DO UPDATE SET kind=EXCLUDED.kind,retry_at=EXCLUDED.retry_at
 WHERE okwhip_mail_campaign_limit.retry_at<EXCLUDED.retry_at`, limit.Kind, limit.RetryAt.Unix())
		if err != nil {
			return err
		}
		if limit.Kind == dailyLimit || limit.Kind == monthlyLimit {
			if err := pauseManagedCampaigns(ctx, tx); err != nil {
				return err
			}
		}
		if replay {
			return nil
		}
		// A 429 from a sole initial attempt proves it wasn't sent. A concurrent
		// retry or previously uncertain attempt might already have been accepted.
		_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='rejected',error_code=?,updated_at=?
 WHERE dispatch_key=? AND attempt=? AND idempotency_key=? AND state='sending' AND error_code=''`,
			limit.Kind, ledgerNow().Unix(), key, attempt, idempotencyKey)
		return err
	})
}

func pauseManagedCampaigns(ctx context.Context, tx gdb.TX) error {
	// The provider and its ledger are also available in deployments where the
	// sourcing campaign schema is disabled. Pause only managed campaigns.
	row, err := tx.Ctx(ctx).GetOne(`SELECT to_regclass('okwhip_bulk_campaigns') IS NOT NULL AS available`)
	if err != nil || !row["available"].Bool() {
		return err
	}
	_, err = tx.Ctx(ctx).Exec(`UPDATE email_tasks t SET pause=1,task_process=3
 WHERE t.pause=0 AND t.task_process IN (0,1)
 AND EXISTS (SELECT 1 FROM okwhip_bulk_campaigns c WHERE c.task_id=t.id)`)
	return err
}
