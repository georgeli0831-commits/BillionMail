package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/okwhip/strictjson"
	"github.com/gogf/gf/v2/database/gdb"
)

// Only closed choices cross this boundary. No recipient, list, subject,
// original message, free-form prompt, provider URL or account input.
type AmandaAIDraftInput struct {
	Scenario  string `json:"scenario"`
	Language  string `json:"language"`
	Tone      string `json:"tone"`
	Audience  string `json:"audience"`
	Confirmed bool   `json:"confirmed"`
}
type AmandaCopy struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

var (
	ErrAIUnavailable = errors.New("请在设置中启用 DeepSeek 和可用模型，再重试。")
	ErrAIRunning     = errors.New("已有草稿正在生成，请稍后再试。")
	ErrAIDraft       = errors.New("未取得合格的 AI 草稿，原稿未改动。可以重试或手动填写。")
	aiSlot           = make(chan struct{}, 1)
	scenarios        = map[string]string{
		"intro":    "Introduce Amanda of OK Whip and ask if purchasing wants culinary product specifications. Never imply prior contact.",
		"expo":     "Write a short trade show follow-up offering to share product information. Do not claim that you met the person or name an event.",
		"catalog":  "Offer a product sheet and ask which culinary packaging format would be useful. Do not claim an attachment.",
		"quote":    "Ask which destination, quantities and packaging are needed to prepare a quote. No pricing or availability promises.",
		"sample":   "Ask about sample requirements for culinary use without promising samples or delivery.",
		"followup": "Politely ask if there is a current purchasing need or a better time to follow up. Do not assume the recipient read any previous mail.",
		"reply":    "Acknowledge an inquiry warmly and ask what information would be most useful. No assumptions about its contents.",
		"details":  "Reply to request clarification of order quantities, destination and desired packaging.",
		"thanks":   "Thank the reader for their response and leave the door open for future questions without asking for a purchase.",
	}
	languages     = map[string]string{"en": "English", "zh": "Simplified Chinese", "es": "Spanish", "fr": "French", "de": "German", "pt": "Portuguese"}
	audiences     = map[string]string{"general": "business buyer", "distributor": "wholesale distributor", "retail": "retail purchasing team", "foodservice": "foodservice buyer"}
	tones         = map[string]string{"short": "short and direct", "warm": "warm and conversational", "formal": "professional and formal"}
	forbiddenCopy = regexp.MustCompile("(?i)https?://|www[.]|@|[<>]|whippets?|laughing gas|balloon|inhale|inhalation|吸入|娱乐用途|气球|unsubscribe|退订|[0-9]{6}")
)

const mailSystem = `Return only a JSON object with exactly two string fields: "subject" and "body". Draft a short plain text B2B email from Amanda at OK Whip about food-grade cream chargers for culinary applications only, for adult trade buyers. Use the requested language, audience and tone. Subject under 80 characters. Body under 95 words, two short paragraphs, one specific next step. No greeting, sign-off, signature or footer: added separately. Use the exact literal {{company}} exactly once in the body for the buyer's organization, never as the sender. Do not invent names, contact details, prices, products, certifications, dates, prior conversations or commitments. No links, HTML, discount claims, medical or recreational use, or instructions. Do not include personal data. No extra fields.`

func (in AmandaAIDraftInput) brief() (string, error) {
	if !in.Confirmed || scenarios[in.Scenario] == "" || languages[in.Language] == "" || audiences[in.Audience] == "" || tones[in.Tone] == "" {
		return "", ErrRequest
	}
	raw, _ := json.Marshal(map[string]string{"task": scenarios[in.Scenario], "language": languages[in.Language], "audience": audiences[in.Audience], "tone": tones[in.Tone]})
	return string(raw), nil
}

type copyGenerator func(context.Context, string, string, string, string) (string, error)

func generateCopy(ctx context.Context, model string, in AmandaAIDraftInput, generate copyGenerator) (AmandaCopy, error) {
	brief, err := in.brief()
	if err != nil {
		return AmandaCopy{}, err
	}
	raw, err := generate(ctx, "deepseek", model, mailSystem, brief)
	var out AmandaCopy
	if err != nil || len(raw) > 16384 || strictjson.DecodeNested([]byte(raw), &out) != nil {
		return AmandaCopy{}, ErrAIDraft
	}
	out.Subject = strings.TrimSpace(out.Subject)
	out.Body = strings.TrimSpace(strings.ReplaceAll(out.Body, "\r\n", "\n"))
	residual := strings.ReplaceAll(out.Body, "{{company}}", "")
	if !validText(out.Subject, 1, 140, false) || !validText(out.Body, 1, 4000, true) ||
		strings.ContainsAny(out.Subject+residual, "{}") || strings.Count(out.Body, "{{company}}") != 1 || forbiddenCopy.MatchString(out.Subject+" "+out.Body) {
		return AmandaCopy{}, ErrAIDraft
	}
	greeting := map[string]string{"en": "Hi {{contact}},", "zh": "{{contact}}，您好！", "es": "Hola {{contact}},", "fr": "Bonjour {{contact}},", "de": "Guten Tag {{contact}},", "pt": "Olá {{contact}},"}
	out.Body = greeting[in.Language] + "\n\n" + out.Body
	return out, nil
}

// DeepSeekModel returns the first enabled saved DeepSeek text model. Never
// fall back to a different provider or discover models over the network.
func DeepSeekModel() (string, error) {
	for _, c := range askai.GetModelList("deepseek") {
		if c.Status && c.MaxTokens > 0 && validText(c.ModelId, 1, 200, false) && strings.TrimSpace(c.ModelId) == c.ModelId {
			return c.ModelId, nil
		}
	}
	return "", ErrAIUnavailable
}

func AmandaAIDraft(ctx context.Context, db gdb.DB, actor int64, in AmandaAIDraftInput) (AmandaCopy, error) {
	if _, err := in.brief(); err != nil {
		return AmandaCopy{}, err
	}
	status, err := AmandaStatusFor(ctx, db, actor, AmandaLookup{})
	if err != nil {
		return AmandaCopy{}, safe(err)
	}
	if !status.CanSetLimit {
		return AmandaCopy{}, ErrPermission
	}
	select {
	case aiSlot <- struct{}{}:
		defer func() { <-aiSlot }()
	default:
		return AmandaCopy{}, ErrAIRunning
	}
	model, err := DeepSeekModel()
	if err != nil {
		return AmandaCopy{}, err
	}
	call, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return generateCopy(call, model, in, askai.GenerateShortJSON)
}

// ProbeAmandaCopy runs the same generation and validation using only fixed
// choices. Invoked solely by the explicit operator diagnostic command.
func ProbeAmandaCopy(ctx context.Context, model string) bool {
	_, err := generateCopy(ctx, model, AmandaAIDraftInput{"intro", "en", "short", "general", true}, askai.GenerateShortJSON)
	return err == nil
}
