package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type LanguageVersionsReq struct {
	g.Meta        `path:"/email_template/languages" method:"get" tags:"EmailTemplate" summary:"List related language drafts"`
	Authorization string `json:"authorization" in:"header"`
	ID            int    `json:"id" v:"required|min:1"`
}
type LanguageVersionsRes struct {
	api_v1.StandardRes
	Data interface{} `json:"data"`
}

type TranslateLanguageReq struct {
	g.Meta         `path:"/email_template/translate" method:"post" tags:"EmailTemplate" summary:"Create a separate translated draft using a saved AI model"`
	Authorization  string `json:"authorization" in:"header"`
	TemplateID     int    `json:"template_id" v:"required|min:1"`
	SourceLanguage string `json:"source_language" v:"required"`
	TargetLanguage string `json:"target_language" v:"required"`
	Supplier       string `json:"supplier_name" p:"supplier_name" v:"required|max-length:64"`
	Model          string `json:"model_id" p:"model_id" v:"required|max-length:200"`
	IdempotencyKey string `json:"idempotency_key" v:"required|min-length:16|max-length:80"`
}
type TranslateLanguageRes struct {
	api_v1.StandardRes
	Data interface{} `json:"data"`
}

type TranslationStatusReq struct {
	g.Meta        `path:"/email_template/translation_status" method:"get" tags:"EmailTemplate" summary:"Read an existing translation attempt without another model call"`
	Authorization string `json:"authorization" in:"header"`
	Key           string `json:"key" v:"required|min-length:16|max-length:80"`
}
type TranslationStatusRes struct {
	api_v1.StandardRes
	Data interface{} `json:"data"`
}

type TranslationModelsReq struct {
	g.Meta        `path:"/email_template/translation_models" method:"get" tags:"EmailTemplate" summary:"Read saved enabled translation model choices without secrets"`
	Authorization string `json:"authorization" in:"header"`
}
type TranslationModelsRes struct {
	api_v1.StandardRes
	Data interface{} `json:"data"`
}
