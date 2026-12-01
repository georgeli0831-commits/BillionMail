package whatsappcloud

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const window = 24 * time.Hour

var (
	ErrWindowClosed = errors.New("24 小时客服窗口未开启：只有对方最近 24 小时内通过官方接口发来消息后，才能回复自由文本")
	ErrConfirm      = errors.New("请明确确认发送")
	ErrConflict     = errors.New("同一幂等键对应的发送内容不同")
	ErrSendFailed   = errors.New("WhatsApp 官方接口未接受这条消息")
)

// Test seams. Production always goes through the HTTPS broker's exact
// whatsapp purpose; there is no direct fallback.
var (
	graphBase     = "https://graph.facebook.com"
	newHTTPClient = func() (*http.Client, error) {
		if !brokerhttp.Enabled() {
			return nil, ErrDisabled
		}
		return brokerhttp.Client("whatsapp", 20*time.Second)
	}
)

type SendInput struct {
	IdentityID int64
	DraftID    int64
	Confirm    bool
}

type Outbound struct {
	ID         int64  `json:"id"`
	IdentityID int64  `json:"identity_id"`
	DraftID    int64  `json:"draft_id"`
	WaID       string `json:"wa_id"`
	Text       string `json:"text"`
	Status     string `json:"status"`
	MessageID  string `json:"message_id"`
	ErrorCode  string `json:"error_code"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

func outboundFromRow(row gdb.Record) Outbound {
	return Outbound{ID: row["id"].Int64(), IdentityID: row["identity_id"].Int64(), DraftID: row["draft_id"].Int64(), WaID: row["wa_id"].String(),
		Text: row["text"].String(), Status: row["status"].String(), MessageID: row["message_id"].String(), ErrorCode: row["error_code"].String(),
		CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
}

// windowOpen reports whether a trusted Meta inbound from this number on the
// configured WABA/phone arrived within 24 hours. Future timestamps never count.
func windowOpen(tx gdb.TX, cfg config, waID string) (bool, error) {
	current := now().Unix()
	value, err := tx.GetValue(`SELECT COALESCE(MAX(meta_timestamp),0) FROM okwhip_whatsapp_cloud_inbound WHERE waba_id=? AND phone_number_id=? AND wa_id=? AND meta_timestamp<=?`,
		cfg.WABAID, cfg.PhoneNumberID, waID, current)
	if err != nil {
		return false, err
	}
	last := value.Int64()
	return last > 0 && current-last < int64(window.Seconds()), nil
}

// Send delivers one saved text draft to the identity's own number, only when
// the owner confirms, sending is switched on, the workspace contact policy
// allows it and the official 24-hour window is open. One idempotency key
// sends at most once; a replay returns the recorded attempt.
func Send(ctx context.Context, db gdb.DB, store *whatsapp.Store, input SendInput, actor sourcing.Actor) (Outbound, error) {
	if !input.Confirm {
		return Outbound{}, ErrConfirm
	}
	if actor.ID <= 0 || len(actor.Label) == 0 || len(actor.Label) > 128 || len(actor.IdempotencyKey) < 8 || len(actor.IdempotencyKey) > 128 || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return Outbound{}, whatsapp.ErrInvalid
	}
	cfg, err := sendConfig()
	if err != nil {
		return Outbound{}, ErrDisabled
	}
	client, err := newHTTPClient()
	if err != nil {
		return Outbound{}, ErrDisabled
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(input.IdentityID, 10) + ":" + strconv.FormatInt(input.DraftID, 10)))
	inputHash := hex.EncodeToString(sum[:])
	var record Outbound
	replay := false
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		prior, err := tx.GetOne(`SELECT * FROM okwhip_whatsapp_cloud_outbound WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
		if err != nil {
			return err
		}
		if !prior.IsEmpty() {
			if prior["input_hash"].String() != inputHash {
				return ErrConflict
			}
			record, replay = outboundFromRow(prior), true
			return nil
		}
		target, err := store.SendTargetTx(ctx, tx, input.IdentityID, input.DraftID)
		if err != nil {
			return err
		}
		waID := strings.TrimPrefix(target.Phone, "+")
		if !waIDPattern.MatchString(waID) {
			return whatsapp.ErrForbidden
		}
		open, err := windowOpen(tx, cfg, waID)
		if err != nil {
			return err
		}
		if !open {
			return ErrWindowClosed
		}
		current := now().Unix()
		row, err := tx.GetOne(`INSERT INTO okwhip_whatsapp_cloud_outbound(waba_id,phone_number_id,identity_id,draft_id,wa_id,text,actor_id,actor_label,idempotency_key,input_hash,status,created_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,'sending',?,?) RETURNING *`, cfg.WABAID, cfg.PhoneNumberID, input.IdentityID, input.DraftID, waID, target.Text, actor.ID, actor.Label, actor.IdempotencyKey, inputHash, current, current)
		if err != nil {
			return err
		}
		record = outboundFromRow(row)
		return nil
	})
	if err != nil {
		return Outbound{}, publicSendError(err)
	}
	if replay {
		return record, nil
	}
	// The attempt is committed as "sending" before the request, so a crash or
	// timeout can never lead to an automatic second send.
	messageID, code := post(ctx, client, cfg, record.WaID, record.Text)
	status := "accepted"
	if messageID == "" {
		status = "failed"
	}
	updated, err := db.GetOne(context.Background(), `UPDATE okwhip_whatsapp_cloud_outbound SET status=?,message_id=?,error_code=?,updated_at=? WHERE id=? AND status='sending' RETURNING *`,
		status, messageID, code, now().Unix(), record.ID)
	if err != nil || updated.IsEmpty() {
		return record, ErrUnavailable
	}
	record = outboundFromRow(updated)
	if status == "failed" {
		return record, ErrSendFailed
	}
	return record, nil
}

func publicSendError(err error) error {
	for _, known := range []error{ErrWindowClosed, ErrConflict, ErrDisabled, whatsapp.ErrBlocked, whatsapp.ErrForbidden, whatsapp.ErrNotFound, whatsapp.ErrInvalid, whatsapp.ErrDisabled} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrUnavailable
}

// post sends exactly the single text body the broker accepts. Only the Meta
// message id or a numeric error code is kept; the token never leaves memory.
func post(ctx context.Context, client *http.Client, cfg config, waID, text string) (messageID, code string) {
	body, _ := json.Marshal(map[string]any{"messaging_product": "whatsapp", "recipient_type": "individual", "to": waID, "type": "text",
		"text": map[string]any{"preview_url": false, "body": text}})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, graphBase+"/"+GraphVersion+"/"+cfg.PhoneNumberID+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", "request"
	}
	request.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", "network"
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return "", "network"
	}
	var reply struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &reply)
	if response.StatusCode == http.StatusOK && len(reply.Messages) == 1 && messageIDPattern.MatchString(reply.Messages[0].ID) {
		return reply.Messages[0].ID, ""
	}
	if reply.Error.Code > 0 && reply.Error.Code < 1e9 {
		return "", strconv.Itoa(reply.Error.Code)
	}
	return "", "http_" + strconv.Itoa(response.StatusCode)
}
