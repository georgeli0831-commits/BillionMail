package whatsappcloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// Bounds for one webhook delivery. Meta batches up to 1000 updates; anything
// larger is refused before parsing (body) or before storage (counts).
const (
	MaxBody         = 3 << 20
	maxEntries      = 100
	maxChangesEntry = 100
	maxItems        = 1000
	maxFutureSkew   = 5 * 60
	maxTextRunes    = 4096
	maxCaptionRunes = 1024
)

var (
	ErrSignature = errors.New("webhook signature invalid")
	ErrTooLarge  = errors.New("webhook payload too large")
	ErrPayload   = errors.New("webhook payload invalid")
)

var (
	waIDPattern = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)
	// BSUID: ISO 3166 alpha-2 country code, a period, optionally "ENT." for a
	// parent BSUID, then up to 128 alphanumerics (Meta, business-scoped user IDs).
	bsuidPattern     = regexp.MustCompile(`^[A-Z]{2}\.(?:ENT\.)?[A-Za-z0-9]{1,128}$`)
	messageIDPattern = regexp.MustCompile(`^[A-Za-z0-9._=+/:-]{8,256}$`)
	mediaIDPattern   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,128}$`)
	mimePattern      = regexp.MustCompile(`^[a-z0-9.+-]{1,40}/[a-z0-9.+-]{1,50}$`)
	challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	tsPattern        = regexp.MustCompile(`^[0-9]{1,12}$`)
	typePattern      = regexp.MustCompile(`^[a-z_]{1,24}$`)
)

var now = time.Now

// Verify answers Meta's subscription check. Only the exact mode, the stored
// verify token (constant-time) and a plain challenge are accepted.
func Verify(mode, token, challenge string) (string, error) {
	cfg, err := receiveConfig()
	if err != nil {
		return "", ErrDisabled
	}
	if mode != "subscribe" || !challengePattern.MatchString(challenge) || subtle.ConstantTimeCompare([]byte(token), []byte(cfg.VerifyToken)) != 1 {
		return "", ErrSignature
	}
	return challenge, nil
}

// ValidSignature checks X-Hub-Signature-256 against the raw body with the app secret.
func validSignature(raw []byte, header, secret string) bool {
	value, ok := strings.CutPrefix(header, "sha256=")
	if !ok || len(value) != 64 {
		return false
	}
	got, err := hex.DecodeString(value)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	return hmac.Equal(got, mac.Sum(nil))
}

type payload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				MessagingProduct string `json:"messaging_product"`
				Metadata         struct {
					PhoneNumberID string `json:"phone_number_id"`
				} `json:"metadata"`
				Messages []inboundMessage `json:"messages"`
				Statuses []statusUpdate   `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type inboundMessage struct {
	ID         string `json:"id"`
	From       string `json:"from"`
	FromUserID string `json:"from_user_id"`
	Timestamp  string `json:"timestamp"`
	Type       string `json:"type"`
	Text       *struct {
		Body string `json:"body"`
	} `json:"text"`
	Image *struct {
		ID       string `json:"id"`
		MimeType string `json:"mime_type"`
		Caption  string `json:"caption"`
	} `json:"image"`
}

type statusUpdate struct {
	ID              string `json:"id"`
	Status          string `json:"status"`
	Timestamp       string `json:"timestamp"`
	RecipientID     string `json:"recipient_id"`
	RecipientUserID string `json:"recipient_user_id"`
	Errors          []struct {
		Code int `json:"code"`
	} `json:"errors"`
}

// Summary reports counts only; message content is never logged.
type Summary struct {
	Messages  int `json:"messages"`
	Statuses  int `json:"statuses"`
	Duplicate int `json:"duplicate"`
	Ignored   int `json:"ignored"`
}

func metaTime(value string) (int64, bool) {
	if !tsPattern.MatchString(value) {
		return 0, false
	}
	ts, err := strconv.ParseInt(value, 10, 64)
	return ts, err == nil && ts > 0 && ts <= now().Unix()+maxFutureSkew
}

func runeLimit(value string, limit int) bool {
	return len([]rune(value)) <= limit && !strings.ContainsRune(value, 0)
}

// Receive verifies the HMAC over the raw body first, then parses and stores
// messages and statuses for the configured WABA and phone number only.
// Unknown numbers are stored unlinked: they never become identities or leads.
func Receive(ctx context.Context, db gdb.DB, raw []byte, signature string) (Summary, error) {
	var summary Summary
	cfg, err := receiveConfig()
	if err != nil {
		return summary, ErrDisabled
	}
	if len(raw) > MaxBody {
		return summary, ErrTooLarge
	}
	if !validSignature(raw, signature, cfg.AppSecret) {
		return summary, ErrSignature
	}
	var body payload
	if json.Unmarshal(raw, &body) != nil || body.Object != "whatsapp_business_account" || len(body.Entry) > maxEntries {
		return summary, ErrPayload
	}
	items := 0
	for _, entry := range body.Entry {
		if len(entry.Changes) > maxChangesEntry {
			return summary, ErrPayload
		}
		for _, change := range entry.Changes {
			items += len(change.Value.Messages) + len(change.Value.Statuses)
		}
	}
	if items > maxItems {
		return summary, ErrPayload
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		linkable, err := identitiesTableExists(tx)
		if err != nil {
			return err
		}
		for _, entry := range body.Entry {
			for _, change := range entry.Changes {
				value := change.Value
				if entry.ID != cfg.WABAID || change.Field != "messages" || value.MessagingProduct != "whatsapp" || value.Metadata.PhoneNumberID != cfg.PhoneNumberID {
					summary.Ignored += len(value.Messages) + len(value.Statuses)
					continue
				}
				for _, message := range value.Messages {
					stored, ok, err := storeMessage(tx, cfg, message, linkable)
					if err != nil {
						return err
					}
					switch {
					case !ok:
						summary.Ignored++
					case stored:
						summary.Messages++
					default:
						summary.Duplicate++
					}
				}
				for _, status := range value.Statuses {
					stored, ok, err := storeStatus(tx, cfg, status)
					if err != nil {
						return err
					}
					switch {
					case !ok:
						summary.Ignored++
					case stored:
						summary.Statuses++
					default:
						summary.Duplicate++
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return Summary{}, ErrUnavailable
	}
	return summary, nil
}

var ErrUnavailable = errors.New("WhatsApp 官方接口存储不可用")

func identitiesTableExists(tx gdb.TX) (bool, error) {
	value, err := tx.GetValue(`SELECT to_regclass('okwhip_whatsapp_identities') IS NOT NULL`)
	if err != nil {
		return false, err
	}
	return value.Bool(), nil
}

func storeMessage(tx gdb.TX, cfg config, m inboundMessage, linkable bool) (stored, ok bool, err error) {
	ts, valid := metaTime(m.Timestamp)
	if !valid || !messageIDPattern.MatchString(m.ID) || !validSender(m.From, m.FromUserID) || len(m.Type) == 0 || len(m.Type) > 24 {
		return false, false, nil
	}
	text, mediaID, mime, caption := "", "", "", ""
	switch m.Type {
	case "text":
		if m.Text == nil || !runeLimit(m.Text.Body, maxTextRunes) {
			return false, false, nil
		}
		text = m.Text.Body
	case "image":
		if m.Image == nil || !mediaIDPattern.MatchString(m.Image.ID) || !mimePattern.MatchString(m.Image.MimeType) || !runeLimit(m.Image.Caption, maxCaptionRunes) {
			return false, false, nil
		}
		mediaID, mime, caption = m.Image.ID, m.Image.MimeType, m.Image.Caption
	default:
		// Other types are recorded by type only; their content is not stored.
		if !typePattern.MatchString(m.Type) {
			return false, false, nil
		}
	}
	var identity any
	// Only an exact phone match links an identity; a BSUID-only sender stays
	// unlinked (no phone is guessed and no lead is created).
	if linkable && m.From != "" {
		rows, err := tx.GetAll(`SELECT id FROM okwhip_whatsapp_identities WHERE phone=? LIMIT 2`, "+"+m.From)
		if err != nil {
			return false, false, err
		}
		if len(rows) == 1 {
			identity = rows[0]["id"].Int64()
		}
	}
	result, err := tx.Exec(`INSERT INTO okwhip_whatsapp_cloud_inbound(waba_id,phone_number_id,message_id,wa_id,user_id,identity_id,type,text,media_id,media_mime,caption,meta_timestamp,received_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (waba_id,phone_number_id,message_id) DO NOTHING`,
		cfg.WABAID, cfg.PhoneNumberID, m.ID, m.From, m.FromUserID, identity, m.Type, text, mediaID, mime, caption, ts, now().Unix())
	if err != nil {
		return false, false, err
	}
	n, err := result.RowsAffected()
	return n == 1, true, err
}

// validSender accepts a phone (wa_id), a BSUID, or both; a present but
// malformed value refuses the item.
func validSender(phone, bsuid string) bool {
	if phone == "" && bsuid == "" {
		return false
	}
	return (phone == "" || waIDPattern.MatchString(phone)) && (bsuid == "" || bsuidPattern.MatchString(bsuid))
}

var statusRank = map[string]int{"accepted": 0, "sent": 1, "delivered": 2, "read": 3}

// advance is monotonic: failed is terminal and lower ranks never replace higher.
func advance(current, incoming string) string {
	if current == "failed" || incoming == "failed" {
		return "failed"
	}
	if statusRank[incoming] > statusRank[current] {
		return incoming
	}
	return current
}

// lockMessage serializes the webhook status path and the send path on one
// Meta message id, so a status that arrives before Send records the id is
// always seen by whichever transaction commits second.
func lockMessage(tx gdb.TX, cfg config, messageID string) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(1463894833, hashtext(?))`, cfg.WABAID+"|"+cfg.PhoneNumberID+"|"+messageID)
	return err
}

// reconcile folds every stored status of the outbound message into its record.
// The recipient must be the number we sent to; a BSUID-only status (phone
// omitted by Meta) matches by the Meta message id of our own send.
func reconcile(tx gdb.TX, cfg config, messageID string) error {
	row, err := tx.GetOne(`SELECT id,status,wa_id,error_code FROM okwhip_whatsapp_cloud_outbound WHERE waba_id=? AND phone_number_id=? AND message_id=? FOR UPDATE`, cfg.WABAID, cfg.PhoneNumberID, messageID)
	if err != nil || row.IsEmpty() {
		return err
	}
	current, code := row["status"].String(), row["error_code"].String()
	if _, tracked := statusRank[current]; !tracked {
		return nil // sending/unknown/failed are never advanced here
	}
	rows, err := tx.GetAll(`SELECT status,error_code FROM okwhip_whatsapp_cloud_statuses WHERE waba_id=? AND phone_number_id=? AND message_id=?
 AND (recipient_id=? OR (recipient_id='' AND recipient_user_id<>'')) ORDER BY id`, cfg.WABAID, cfg.PhoneNumberID, messageID, row["wa_id"].String())
	if err != nil {
		return err
	}
	next := current
	for _, status := range rows {
		value := advance(next, status["status"].String())
		if value == "failed" && next != "failed" {
			code = status["error_code"].String()
		}
		next = value
	}
	if next == current {
		return nil
	}
	_, err = tx.Exec(`UPDATE okwhip_whatsapp_cloud_outbound SET status=?,error_code=?,updated_at=? WHERE id=?`, next, code, now().Unix(), row["id"].Int64())
	return err
}

func storeStatus(tx gdb.TX, cfg config, s statusUpdate) (stored, ok bool, err error) {
	ts, valid := metaTime(s.Timestamp)
	if s.Status != "sent" && s.Status != "delivered" && s.Status != "read" && s.Status != "failed" {
		valid = false
	}
	if !valid || !messageIDPattern.MatchString(s.ID) || !validSender(s.RecipientID, s.RecipientUserID) || len(s.Errors) > 10 {
		return false, false, nil
	}
	code := ""
	if len(s.Errors) > 0 && s.Errors[0].Code > 0 && s.Errors[0].Code < 1e9 {
		code = strconv.Itoa(s.Errors[0].Code)
	}
	if err := lockMessage(tx, cfg, s.ID); err != nil {
		return false, false, err
	}
	result, err := tx.Exec(`INSERT INTO okwhip_whatsapp_cloud_statuses(waba_id,phone_number_id,message_id,status,recipient_id,recipient_user_id,error_code,meta_timestamp,received_at)
 VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT (waba_id,phone_number_id,message_id,status) DO NOTHING`,
		cfg.WABAID, cfg.PhoneNumberID, s.ID, s.Status, s.RecipientID, s.RecipientUserID, code, ts, now().Unix())
	if err != nil {
		return false, false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, true, err
	}
	// Reconcile on duplicates too, so a status stored before Send recorded
	// the message id is repaired by any later delivery.
	return n == 1, true, reconcile(tx, cfg, s.ID)
}
