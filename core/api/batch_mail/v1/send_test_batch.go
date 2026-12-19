package v1

import (
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type SendTestEmailBatchReq struct {
	g.Meta         `path:"/batch_mail/task/send_test_batch" method:"post" tags:"BatchMail" summary:"Send one batch of test emails"`
	Addresser      string   `json:"addresser"`
	Subject        string   `json:"subject"`
	Recipients     []string `json:"recipients"`
	TemplateId     int      `json:"template_id"`
	TemplateSHA256 string   `json:"template_sha256"`
	RequestID      string   `json:"request_id"`
	Confirmed      bool     `json:"confirmed"`
}

type TestEmailBatchRecipient struct {
	Recipient  string `json:"recipient"`
	Status     string `json:"status"`
	ProviderID string `json:"provider_id,omitempty"`
	Message    string `json:"message,omitempty"`
}

type TestEmailBatchData struct {
	RequestID string                    `json:"request_id"`
	Results   []TestEmailBatchRecipient `json:"results"`
}

type SendTestEmailBatchRes struct {
	api_v1.StandardRes
}
