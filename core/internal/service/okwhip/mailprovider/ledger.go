package mailprovider

// Okwhip modification, 2026-12-01: a durable dispatch ledger for queued mail.
// A caller that can be restarted (campaigns) passes a stable dispatch key. The
// Message-ID is reserved before the message is built, and the exact request
// body, idempotency key and outcome are stored before and after the single
// provider call. Crash recovery of the same dispatch therefore reuses the same
// Message-ID, key and bytes (the provider deduplicates for 24 hours). After
// that window an unresolved attempt is never re-sent automatically.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// replayWindow stays inside Resend's 24-hour idempotency retention.
const replayWindow = 23 * time.Hour

var (
	ErrNeedsReview = errors.New("上次 HTTPS 发送结果未确认且已超过服务商防重窗口：不会自动重发，请人工核对该收件人是否已收到")
	// ErrIdentityDrift: an unresolved attempt was frozen for another sender or
	// recipient set. It is neither replayed nor replaced by a new attempt.
	ErrIdentityDrift = errors.New("上次 HTTPS 发送结果未确认，且发件人或收件人已变化：不会改发到新地址，也不会重发旧内容，请人工核对")
	dispatchKey      = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}:[0-9A-Za-z:_-]{1,120}$`)
	ledgerNow        = time.Now
)

// SchemaStatements creates the additive, empty ledger.
func SchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_mail_https_dispatch (
 dispatch_key VARCHAR(160) PRIMARY KEY, message_id VARCHAR(255) NOT NULL, attempt INTEGER NOT NULL DEFAULT 0,
 idempotency_key VARCHAR(64) NOT NULL DEFAULT '', payload BYTEA, payload_hash CHAR(64) NOT NULL DEFAULT '',
 state VARCHAR(16) NOT NULL, provider_id VARCHAR(200) NOT NULL DEFAULT '', error_code VARCHAR(32) NOT NULL DEFAULT '',
 first_attempt_at BIGINT NOT NULL DEFAULT 0, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 CHECK(state IN ('reserved','sending','accepted','rejected','unknown')))`,
		`CREATE TABLE IF NOT EXISTS okwhip_mail_test_batches (
 batch_key CHAR(64) PRIMARY KEY, confirmation_hash CHAR(64) NOT NULL, created_at BIGINT NOT NULL)`,
		campaignLimitSchema, campaignQuotaSchema}
}

// ValidDispatchKey reports whether key can identify one ledger row.
func ValidDispatchKey(key string) bool { return dispatchKey.MatchString(key) }

// ReserveMessageID returns the Message-ID of an existing dispatch, or stores
// generate() as its Message-ID. Call it before tracking links are built.
func ReserveMessageID(ctx context.Context, db gdb.DB, key string, generate func() string) (string, error) {
	if !ValidDispatchKey(key) {
		return "", ErrMessage
	}
	id := generate()
	if id == "" || len(id) > 255 || !clean(id) {
		return "", ErrMessage
	}
	current := ledgerNow().Unix()
	if _, err := db.Exec(ctx, `INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,created_at,updated_at) VALUES (?,?,'reserved',?,?) ON CONFLICT (dispatch_key) DO NOTHING`, key, id, current, current); err != nil {
		return "", notStarted(ErrStorage)
	}
	value, err := db.GetValue(ctx, `SELECT message_id FROM okwhip_mail_https_dispatch WHERE dispatch_key=?`, key)
	if err != nil || value.String() == "" {
		return "", notStarted(ErrStorage)
	}
	return value.String(), nil
}

type plan struct {
	replay  bool
	done    *Result
	payload []byte
	key     string
	attempt int
}

// sameIdentity reports whether the frozen request is for exactly the current
// sender and recipients, and its sender domain is still allowed now.
func sameIdentity(cfg config, frozen []byte, current request) bool {
	var stored request
	if json.Unmarshal(frozen, &stored) != nil || stored.From != current.From || len(stored.To) != len(current.To) {
		return false
	}
	for i := range stored.To {
		if stored.To[i] != current.To[i] {
			return false
		}
	}
	from, err := mail.ParseAddress(stored.From)
	return err == nil && cfg.Domains[domainOf(from.Address)]
}

func idempotencyFor(key string, attempt int) string {
	sum := sha256.Sum256([]byte(key + "\n" + strconv.Itoa(attempt)))
	return "dk-" + hex.EncodeToString(sum[:])[:48]
}

// begin decides, under a row lock, whether this dispatch may call the provider
// and with which exact bytes. It commits the decision before any network I/O.
func begin(ctx context.Context, db gdb.DB, cfg config, key, messageID string, currentReq request, payload []byte, beforeDispatch func(context.Context, gdb.TX) error, noRetryAfterRejection bool) (plan, error) {
	var p plan
	var policyErr error
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if beforeDispatch != nil {
			policyErr = beforeDispatch(ctx, tx)
			if policyErr != nil {
				return policyErr
			}
		}
		current := ledgerNow().Unix()
		if _, err := tx.Exec(`INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,created_at,updated_at) VALUES (?,?,'reserved',?,?) ON CONFLICT (dispatch_key) DO NOTHING`, key, messageID, current, current); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_mail_https_dispatch WHERE dispatch_key=? FOR UPDATE`, key)
		if err != nil || row.IsEmpty() {
			return ErrStorage
		}
		if row["message_id"].String() != messageID {
			// The message was built with another Message-ID than the reserved one.
			return ErrMessage
		}
		if strings.HasPrefix(key, "manual-test:") && len(row["payload"].Bytes()) > 0 {
			sum := sha256.Sum256(payload)
			if row["payload_hash"].String() != hex.EncodeToString(sum[:]) {
				return ErrIdentityDrift
			}
		}
		state := row["state"].String()
		if state == "rejected" && noRetryAfterRejection {
			return ErrRejected
		}
		switch state {
		case "accepted":
			// Acceptance only confirms the frozen sender and recipients.
			if !sameIdentity(cfg, row["payload"].Bytes(), currentReq) {
				return ErrIdentityDrift
			}
			p.done = &Result{ID: row["provider_id"].String(), Replayed: true}
			return nil
		case "sending", "unknown":
			if current-row["first_attempt_at"].Int64() >= int64(replayWindow.Seconds()) {
				return ErrNeedsReview
			}
			// Same dispatch, same key, same stored bytes: the provider dedupes.
			// The state is left as it is; only a provider outcome changes it.
			p.replay, p.payload, p.key, p.attempt = true, row["payload"].Bytes(), row["idempotency_key"].String(), row["attempt"].Int()
			if len(p.payload) == 0 || p.key == "" {
				return ErrStorage
			}
			if !sameIdentity(cfg, p.payload, currentReq) {
				return ErrIdentityDrift
			}
			// A second call might already be in flight. From now on, a later
			// refusal must never prove that this entire attempt was unsent.
			_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET error_code='replay_started' WHERE dispatch_key=? AND state='sending'`, key)
			return err
		default: // reserved, or rejected (definitely not sent): a fresh attempt
			attempt := row["attempt"].Int() + 1
			if state == "rejected" && knownLimit(row["error_code"].String()) {
				payload = row["payload"].Bytes()
				if !sameIdentity(cfg, payload, currentReq) {
					return ErrIdentityDrift
				}
				if current-row["first_attempt_at"].Int64() < int64(replayWindow.Seconds()) {
					p.payload, p.key, p.attempt = payload, row["idempotency_key"].String(), row["attempt"].Int()
					if p.key == "" {
						return ErrStorage
					}
					_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='sending',error_code='',updated_at=? WHERE dispatch_key=?`, current, key)
					return err
				}
				// This attempt was definitively refused. A newer key is safe
				// past the provider's window, using the same frozen bytes.
			}
			sum := sha256.Sum256(payload)
			p.payload, p.key, p.attempt = payload, idempotencyFor(key, attempt), attempt
			_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='sending',attempt=?,idempotency_key=?,payload=?,payload_hash=?,provider_id='',error_code='',first_attempt_at=?,updated_at=? WHERE dispatch_key=?`,
				attempt, p.key, payload, hex.EncodeToString(sum[:]), current, current, key)
			return err
		}
	})
	if policyErr != nil {
		return plan{}, policyErr
	}
	if errors.Is(err, ErrNeedsReview) || errors.Is(err, ErrMessage) || errors.Is(err, ErrIdentityDrift) || errors.Is(err, ErrRejected) {
		return plan{}, err
	}
	if err != nil {
		return plan{}, notStarted(ErrStorage)
	}
	return p, nil
}

// finish records a provider outcome for exactly this attempt and key, with a
// fresh bounded context so a cancelled request still leaves an accurate row.
// Accepted is terminal and may promote an unknown attempt (a concurrent
// request with the same key was accepted). Unknown and rejected only replace
// "sending": a late error never overwrites acceptance or an earlier unknown.
// A result for an older attempt matches no row. Not-started work (outcome "")
// changes nothing, so a blocked replay keeps its original uncertainty and key.
func finish(db gdb.DB, key string, attempt int, idempotencyKey, outcome, providerID, code string) error {
	if outcome == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	allowed := "state='sending'"
	if outcome == "rejected" {
		allowed += " AND error_code<>'replay_started'"
	}
	if outcome == "accepted" {
		// Explicit acceptance of this exact attempt/key outranks an earlier
		// rejection or unknown from a concurrent call; accepted stays terminal.
		allowed = "state IN ('sending','unknown','rejected')"
	}
	_, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state=?,provider_id=?,error_code=?,updated_at=? WHERE dispatch_key=? AND attempt=? AND idempotency_key=? AND `+allowed,
		outcome, providerID, code, ledgerNow().Unix(), key, attempt, idempotencyKey)
	return err
}
