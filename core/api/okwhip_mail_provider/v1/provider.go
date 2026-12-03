// Okwhip modification, 2026-12-01: HTTPS email provider owner settings. Admin only.
package v1

import (
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type SettingsReq struct {
	g.Meta `path:"/okwhip/mail/provider/settings" method:"get" tags:"HTTPS邮件服务" summary:"HTTPS email provider settings (no secrets)"`
}
type SettingsRes struct {
	api_v1.StandardRes
	Data mailprovider.SettingsView `json:"data"`
}

type SettingsSaveReq struct {
	g.Meta             `path:"/okwhip/mail/provider/settings/save" method:"post" tags:"HTTPS邮件服务" summary:"Save HTTPS email provider settings"`
	Enabled            bool                          `json:"enabled"`
	APIKey             string                        `json:"api_key" v:"max-length:256"`
	ClearAPIKey        bool                          `json:"clear_api_key"`
	Domains            []string                      `json:"domains" v:"array"`
	SenderIdentities   []mailprovider.SenderIdentity `json:"sender_identities" v:"array"`
	DefaultSenderEmail *string                       `json:"default_sender_email"`
	PostalAddress      *string                       `json:"postal_address"`
	Password           string                        `json:"password" v:"required|max-length:256"`
}
