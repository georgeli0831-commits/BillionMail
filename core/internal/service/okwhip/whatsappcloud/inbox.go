package whatsappcloud

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

type Inbound struct {
	ID            int64  `json:"id"`
	WaID          string `json:"wa_id"`
	UserID        string `json:"user_id"`
	IdentityID    int64  `json:"identity_id"`
	Type          string `json:"type"`
	Text          string `json:"text"`
	MediaID       string `json:"media_id"`
	MediaMime     string `json:"media_mime"`
	Caption       string `json:"caption"`
	MetaTimestamp int64  `json:"meta_timestamp"`
	ReceivedAt    int64  `json:"received_at"`
	// WindowOpen is only true for phone senders: replies go to the phone
	// number, so a BSUID-only sender cannot be answered from here yet.
	WindowOpen bool `json:"window_open"`
}

type Page[T any] struct {
	List  []T `json:"list"`
	Total int `json:"total"`
}

// Inbox lists received messages for the configured WABA/phone, newest first.
// Unlinked numbers are shown as such; nothing here creates a lead.
func Inbox(ctx context.Context, db gdb.DB, limit, offset int) (Page[Inbound], error) {
	page := Page[Inbound]{List: []Inbound{}}
	cfg, err := receiveConfig()
	if err != nil {
		return page, ErrDisabled
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		return page, ErrPayload
	}
	total, err := db.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound WHERE waba_id=? AND phone_number_id=?`, cfg.WABAID, cfg.PhoneNumberID)
	if err != nil {
		return page, ErrUnavailable
	}
	rows, err := db.GetAll(ctx, `SELECT * FROM okwhip_whatsapp_cloud_inbound WHERE waba_id=? AND phone_number_id=? ORDER BY id DESC LIMIT ? OFFSET ?`, cfg.WABAID, cfg.PhoneNumberID, limit, offset)
	if err != nil {
		return page, ErrUnavailable
	}
	current := now().Unix()
	page.Total = total
	for _, row := range rows {
		ts := row["meta_timestamp"].Int64()
		page.List = append(page.List, Inbound{ID: row["id"].Int64(), WaID: row["wa_id"].String(), UserID: row["user_id"].String(), IdentityID: row["identity_id"].Int64(), Type: row["type"].String(),
			Text: row["text"].String(), MediaID: row["media_id"].String(), MediaMime: row["media_mime"].String(), Caption: row["caption"].String(),
			MetaTimestamp: ts, ReceivedAt: row["received_at"].Int64(), WindowOpen: row["wa_id"].String() != "" && ts <= current && current-ts < int64(window.Seconds())})
	}
	return page, nil
}

// Sent lists one identity's official send attempts with their latest status.
func Sent(ctx context.Context, db gdb.DB, identityID int64, limit int) ([]Outbound, error) {
	list := []Outbound{}
	if identityID <= 0 || limit < 1 || limit > 100 {
		return list, ErrPayload
	}
	rows, err := db.GetAll(ctx, `SELECT * FROM okwhip_whatsapp_cloud_outbound WHERE identity_id=? ORDER BY id DESC LIMIT ?`, identityID, limit)
	if err != nil {
		return list, ErrUnavailable
	}
	for _, row := range rows {
		list = append(list, outboundFromRow(row))
	}
	return list, nil
}
