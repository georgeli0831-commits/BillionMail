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
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// replayWindow stays inside Resend's 24-hour idempotency retention.
const replayWindow = 23 * time.Hour

var (
	ErrNeedsReview = errors.New("上次 HTTPS 发送结果未确认且已超过服务商防重窗口：不会自动重发，请人工核对该收件人是否已收到")
	dispatchKey    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}:[0-9A-Za-z:_-]{1,120}$`)
	ledgerNow      = time.Now
)

// SchemaStatements creates the additive, empty ledger.
func SchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_mail_https_dispatch (
 dispatch_key VARCHAR(160) PRIMARY KEY, message_id VARCHAR(255) NOT NULL, attempt INTEGER NOT NULL DEFAULT 0,
 idempotency_key VARCHAR(64) NOT NULL DEFAULT '', payload BYTEA, payload_hash CHAR(64) NOT NULL DEFAULT '',
 state VARCHAR(16) NOT NULL, provider_id VARCHAR(200) NOT NULL DEFAULT '', error_code VARCHAR(32) NOT NULL DEFAULT '',
 first_attempt_at BIGINT NOT NULL DEFAULT 0, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 CHECK(state IN ('reserved','sending','accepted','rejected','unknown')))`}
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
}

func idempotencyFor(key string, attempt int) string {
	sum := sha256.Sum256([]byte(key + "\n" + strconv.Itoa(attempt)))
	return "dk-" + hex.EncodeToString(sum[:])[:48]
}

// begin decides, under a row lock, whether this dispatch may call the provider
// and with which exact bytes. It commits the decision before any network I/O.
func begin(ctx context.Context, db gdb.DB, key, messageID string, payload []byte) (plan, error) {
	var p plan
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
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
		switch state := row["state"].String(); state {
		case "accepted":
			p.done = &Result{ID: row["provider_id"].String(), Replayed: true}
			return nil
		case "sending", "unknown":
			if current-row["first_attempt_at"].Int64() >= int64(replayWindow.Seconds()) {
				return ErrNeedsReview
			}
			// Same dispatch, same key, same stored bytes: the provider dedupes.
			p.replay, p.payload, p.key = true, row["payload"].Bytes(), row["idempotency_key"].String()
			if len(p.payload) == 0 || p.key == "" {
				return ErrStorage
			}
			_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='sending',updated_at=? WHERE dispatch_key=?`, current, key)
			return err
		default: // reserved, or rejected (definitely not sent): a fresh attempt
			attempt := row["attempt"].Int() + 1
			sum := sha256.Sum256(payload)
			p.payload, p.key = payload, idempotencyFor(key, attempt)
			_, err = tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='sending',attempt=?,idempotency_key=?,payload=?,payload_hash=?,provider_id='',error_code='',first_attempt_at=?,updated_at=? WHERE dispatch_key=?`,
				attempt, p.key, payload, hex.EncodeToString(sum[:]), current, current, key)
			return err
		}
	})
	if errors.Is(err, ErrNeedsReview) || errors.Is(err, ErrMessage) {
		return plan{}, err
	}
	if err != nil {
		return plan{}, notStarted(ErrStorage)
	}
	return p, nil
}

// finish records the outcome with a fresh bounded context, so a cancelled
// request still leaves an accurate ledger row.
func finish(db gdb.DB, key, state, providerID, code string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state=?,provider_id=?,error_code=?,updated_at=? WHERE dispatch_key=? AND state='sending'`, state, providerID, code, ledgerNow().Unix(), key)
	return err
}
