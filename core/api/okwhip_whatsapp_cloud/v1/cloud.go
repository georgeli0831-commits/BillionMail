// Okwhip modification, 2026-12-01: WhatsApp Business Cloud API owner settings,
// webhook inbox and the explicit manual send path. Admin only.
package v1

import (
	"billionmail-core/internal/service/okwhip/whatsappcloud"
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type SettingsReq struct {
	g.Meta `path:"/okwhip/whatsapp/cloud/settings" method:"get" tags:"WhatsApp官方接口" summary:"WhatsApp Cloud API settings (no secrets)"`
}
type SettingsRes struct {
	api_v1.StandardRes
	Data whatsappcloud.SettingsView `json:"data"`
}

type SettingsSaveReq struct {
	g.Meta                `path:"/okwhip/whatsapp/cloud/settings/save" method:"post" tags:"WhatsApp官方接口" summary:"Save WhatsApp Cloud API settings"`
	Enabled               bool   `json:"enabled"`
	SendEnabled           bool   `json:"send_enabled"`
	PhoneNumberID         string `json:"phone_number_id" v:"max-length:20"`
	WABAID                string `json:"waba_id" v:"max-length:20"`
	AccessToken           string `json:"access_token" v:"max-length:1000"`
	AppSecret             string `json:"app_secret" v:"max-length:128"`
	ClearAccessToken      bool   `json:"clear_access_token"`
	RegenerateVerifyToken bool   `json:"regenerate_verify_token"`
	Password              string `json:"password" v:"required|max-length:256"`
}

type InboxReq struct {
	g.Meta `path:"/okwhip/whatsapp/cloud/inbox" method:"get" tags:"WhatsApp官方接口" summary:"Received WhatsApp messages"`
	Limit  int `json:"limit" v:"min:1|max:100" d:"20"`
	Offset int `json:"offset" v:"min:0|max:100000" d:"0"`
}
type InboxRes struct {
	api_v1.StandardRes
	Data whatsappcloud.Page[whatsappcloud.Inbound] `json:"data"`
}

type SentReq struct {
	g.Meta     `path:"/okwhip/whatsapp/cloud/sent" method:"get" tags:"WhatsApp官方接口" summary:"Official send attempts of one identity"`
	IdentityID int64 `json:"identity_id" v:"required|min:1"`
}
type SentRes struct {
	api_v1.StandardRes
	Data []whatsappcloud.Outbound `json:"data"`
}

type SendReq struct {
	g.Meta         `path:"/okwhip/whatsapp/cloud/send" method:"post" tags:"WhatsApp官方接口" summary:"Manually send one saved text draft"`
	IdentityID     int64  `json:"identity_id" v:"required|min:1"`
	DraftID        int64  `json:"draft_id" v:"required|min:1"`
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key" v:"required|length:8,128"`
}
type SendRes struct {
	api_v1.StandardRes
	Data whatsappcloud.Outbound `json:"data"`
}
