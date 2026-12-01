package email_template

import (
	"errors"
	"regexp"
)

var ErrLanguageRequest = errors.New("语言版本参数无效")
var ErrLanguageConflict = errors.New("原稿或翻译参数已变化，请新建翻译任务")
var ErrLanguagePending = errors.New("翻译任务已提交，状态尚未确认；请读取原任务，勿重复调用模型")
var languageKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`)

var TranslationLanguages = []LanguageChoice{
	{"auto", "自动识别"}, {"en", "English"}, {"zh-CN", "简体中文"}, {"es", "Español"},
	{"fr", "Français"}, {"de", "Deutsch"}, {"pt", "Português"}, {"it", "Italiano"}, {"ar", "العربية"}, {"ja", "日本語"},
}

type LanguageChoice struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}
type TranslateTemplateInput struct {
	TemplateID     int    `json:"template_id"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	Supplier       string `json:"supplier_name"`
	Model          string `json:"model_id"`
	IdempotencyKey string `json:"idempotency_key"`
}
type LanguageVersion struct {
	TemplateID int    `json:"template_id"`
	RootID     int    `json:"root_id"`
	ParentID   int    `json:"parent_id"`
	Locale     string `json:"locale"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
}
type TranslationJob struct {
	Key              string `json:"key"`
	State            string `json:"state"`
	TemplateID       int    `json:"template_id"`
	TargetLanguage   string `json:"target_language"`
	ResultTemplateID int    `json:"result_template_id"`
	ErrorCode        string `json:"error_code"`
	ValidationReason string `json:"validation_reason,omitempty"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
	Fingerprint      string `json:"-"`
}

func validLanguage(code string, auto bool) bool {
	for _, item := range TranslationLanguages {
		if item.Code == code {
			return auto || code != "auto"
		}
	}
	return false
}
