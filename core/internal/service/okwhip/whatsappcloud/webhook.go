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
	waIDPattern      = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)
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
	ID        string `json:"id"`
	From      string `json:"from"`
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Text      *struct {
		Body string `json:"body"`
	} `json:"text"`
	Image *struct {
		ID       string `json:"id"`
		MimeType string `json:"mime_type"`
		Caption  string `json:"caption"`
	} `json:"image"`
}

type statusUpdate struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Timestamp   string `json:"timestamp"`
	RecipientID string `json:"recipient_id"`
	Errors      []struct {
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
	if !valid || !messageIDPattern.MatchString(m.ID) || !waIDPattern.MatchString(m.From) || len(m.Type) == 0 || len(m.Type) > 24 {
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
	if linkable {
		rows, err := tx.GetAll(`SELECT id FROM okwhip_whatsapp_identities WHERE phone=? LIMIT 2`, "+"+m.From)
		if err != nil {
			return false, false, err
		}
		if len(rows) == 1 {
			identity = rows[0]["id"].Int64()
		}
	}
	result, err := tx.Exec(`INSERT INTO okwhip_whatsapp_cloud_inbound(waba_id,phone_number_id,message_id,wa_id,identity_id,type,text,media_id,media_mime,caption,meta_timestamp,received_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (waba_id,phone_number_id,message_id) DO NOTHING`,
		cfg.WABAID, cfg.PhoneNumberID, m.ID, m.From, identity, m.Type, text, mediaID, mime, caption, ts, now().Unix())
	if err != nil {
		return false, false, err
	}
	n, err := result.RowsAffected()
	return n == 1, true, err
}

var statusRank = map[string]int{"accepted": 0, "sent": 1, "delivered": 2, "read": 3}

func storeStatus(tx gdb.TX, cfg config, s statusUpdate) (stored, ok bool, err error) {
	ts, valid := metaTime(s.Timestamp)
	if s.Status != "sent" && s.Status != "delivered" && s.Status != "read" && s.Status != "failed" {
		valid = false
	}
	if !valid || !messageIDPattern.MatchString(s.ID) || !waIDPattern.MatchString(s.RecipientID) || len(s.Errors) > 10 {
		return false, false, nil
	}
	code := ""
	if len(s.Errors) > 0 && s.Errors[0].Code > 0 && s.Errors[0].Code < 1e9 {
		code = strconv.Itoa(s.Errors[0].Code)
	}
	result, err := tx.Exec(`INSERT INTO okwhip_whatsapp_cloud_statuses(waba_id,phone_number_id,message_id,status,recipient_id,error_code,meta_timestamp,received_at)
 VALUES (?,?,?,?,?,?,?,?) ON CONFLICT (waba_id,phone_number_id,message_id,status) DO NOTHING`,
		cfg.WABAID, cfg.PhoneNumberID, s.ID, s.Status, s.RecipientID, code, ts, now().Unix())
	if err != nil {
		return false, false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return false, true, err
	}
	// Advance the matching outbound record only forward; failed is terminal.
	// The recipient must match the number we sent to.
	row, err := tx.GetOne(`SELECT id,status FROM okwhip_whatsapp_cloud_outbound WHERE waba_id=? AND phone_number_id=? AND message_id=? AND wa_id=? FOR UPDATE`, cfg.WABAID, cfg.PhoneNumberID, s.ID, s.RecipientID)
	if err != nil || row.IsEmpty() {
		return true, true, err
	}
	current := row["status"].String()
	if current == "failed" {
		return true, true, nil
	}
	if s.Status == "failed" || statusRank[s.Status] > statusRank[current] {
		_, err = tx.Exec(`UPDATE okwhip_whatsapp_cloud_outbound SET status=?,error_code=?,updated_at=? WHERE id=?`, s.Status, code, now().Unix(), row["id"].Int64())
	}
	return true, true, err
}
