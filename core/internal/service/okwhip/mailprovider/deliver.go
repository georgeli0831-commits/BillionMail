package mailprovider

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/outboundpolicy"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Limits mirror the broker's closed "mail" operation.
const (
	MaxRecipients = 50
	MaxBody       = 1 << 20
	maxSubject    = 998
	maxHeaders    = 20
)

const TestBatchDispatchPrefix = "manual-test:batch_"

var (
	ErrMessage   = errors.New("邮件内容不符合 HTTPS 邮件服务的发送规则")
	ErrSender    = errors.New("发件人域名不在已允许的发件域名中")
	ErrRejected  = errors.New("HTTPS 邮件服务拒绝了这封邮件，未发出")
	ErrUncertain = errors.New("HTTPS 邮件服务请求结果不确定，邮件可能已发出，请勿立即重发")
)

// Test seam. Production always goes through the HTTPS broker's exact "mail"
// purpose; there is no direct connection fallback.
var newHTTPClient = func() (*http.Client, error) {
	if !brokerhttp.Enabled() {
		return nil, ErrDisabled
	}
	return brokerhttp.Client("mail", 30*time.Second)
}

var (
	headerName = regexp.MustCompile(`^(?:List-Unsubscribe|List-Unsubscribe-Post|List-Id|X-[A-Za-z0-9-]{1,60})$`)
	idemKey    = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
)

// Mail is one already-composed message. Headers holds only pass-through
// headers; From/To/Subject/Content-Type are carried by the fields.
type Mail struct {
	From           string // "Name <addr>" or addr; addr must be on an allowed domain
	To             []string
	Subject        string
	HTML           string
	Text           string
	ReplyTo        string
	Headers        map[string]string
	IdempotencyKey string
	// DispatchKey, when set, makes the send durable and recoverable through
	// the ledger: MessageID must be the one ReserveMessageID returned.
	DispatchKey string
	MessageID   string
	// BeforeDispatch validates a durable managed recipient in the same
	// database transaction that commits the decision to start the attempt.
	BeforeDispatch func(context.Context, gdb.TX) error
	// NoRetryAfterRejection keeps a definitive refusal terminal for an
	// approved one-attempt campaign. It retains same-key uncertainty recovery.
	NoRetryAfterRejection bool
}

type Result struct {
	ID string
	// Replayed: a ledger row already recorded acceptance; nothing was sent now.
	Replayed bool
}

type request struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	Subject string            `json:"subject"`
	HTML    string            `json:"html,omitempty"`
	Text    string            `json:"text,omitempty"`
	ReplyTo string            `json:"reply_to,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// notStarted marks work that never reached the provider. It wraps the
// outbound policy's disabled error so queues keep the message pending.
func notStarted(reason error) error {
	return fmt.Errorf("%v：%w", reason, &outboundpolicy.DisabledError{})
}

func domainOf(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	return strings.ToLower(address[at+1:])
}

func clean(value string) bool { return !strings.ContainsAny(value, "\r\n\x00") }

func build(cfg config, m Mail) (request, error) {
	from, err := mail.ParseAddress(m.From)
	if err != nil || !clean(m.From) {
		return request{}, ErrMessage
	}
	if !cfg.Domains[domainOf(from.Address)] {
		return request{}, ErrSender
	}
	if len(m.To) == 0 || len(m.To) > MaxRecipients {
		return request{}, ErrMessage
	}
	to := make([]string, 0, len(m.To))
	for _, raw := range m.To {
		address, err := mail.ParseAddress(raw)
		if err != nil || !clean(raw) || address.Name != "" {
			return request{}, ErrMessage
		}
		to = append(to, address.Address)
	}
	subject := strings.TrimSpace(m.Subject)
	if subject == "" || len(subject) > maxSubject || !clean(subject) {
		return request{}, ErrMessage
	}
	if strings.TrimSpace(m.HTML) == "" && strings.TrimSpace(m.Text) == "" {
		return request{}, ErrMessage
	}
	if strings.Contains(m.HTML, "\x00") || strings.Contains(m.Text, "\x00") {
		return request{}, ErrMessage
	}
	req := request{From: from.String(), To: to, Subject: subject, HTML: m.HTML, Text: m.Text}
	if m.ReplyTo != "" {
		reply, err := mail.ParseAddress(m.ReplyTo)
		if err != nil || !clean(m.ReplyTo) {
			return request{}, ErrMessage
		}
		req.ReplyTo = reply.Address
	}
	if len(m.Headers) > maxHeaders {
		return request{}, ErrMessage
	}
	for name, value := range m.Headers {
		if !headerName.MatchString(name) || !clean(value) || len(value) > 2048 {
			return request{}, ErrMessage
		}
		if req.Headers == nil {
			req.Headers = map[string]string{}
		}
		req.Headers[name] = value
	}
	return req, nil
}

// Deliver posts one message once. It never retries: a repeated call with the
// same idempotency key is deduplicated by the provider (24 hours). With a
// DispatchKey the request bytes, key and outcome are kept in the ledger, so a
// recovered dispatch replays the identical request instead of a new one.
//
// Error classes: outbound-policy disabled (nothing attempted, keep pending),
// LimitError (provider rate or quota, keep pending), ErrRejected (provider
// answered a definitive 4xx, not sent), ErrUncertain (may be sent),
// ErrNeedsReview (unresolved and older than the provider's dedupe window).
func Deliver(ctx context.Context, m Mail) (Result, error) {
	if err := outboundpolicy.RequireHTTPS(); err != nil {
		return Result{}, err
	}
	cfg, err := loadConfig()
	if err != nil {
		return Result{}, notStarted(err)
	}
	durable := m.DispatchKey != ""
	campaign := durable && strings.HasPrefix(m.DispatchKey, "campaign:")
	testBatch := durable && strings.HasPrefix(m.DispatchKey, TestBatchDispatchPrefix)
	if durable && (!ValidDispatchKey(m.DispatchKey) || m.MessageID == "") {
		return Result{}, ErrMessage
	}
	if (m.BeforeDispatch != nil && !campaign && !testBatch) || (testBatch && m.BeforeDispatch == nil) {
		return Result{}, ErrMessage
	}
	if m.NoRetryAfterRejection && (!campaign || m.BeforeDispatch == nil) {
		return Result{}, ErrMessage
	}
	if !durable && !idemKey.MatchString(m.IdempotencyKey) {
		return Result{}, ErrMessage
	}
	req, err := build(cfg, m)
	if err != nil {
		return Result{}, err
	}
	if err := requireABTestEnvelope(campaign, m.BeforeDispatch != nil, req.To); err != nil {
		return Result{}, notStarted(err)
	}
	raw, err := json.Marshal(req)
	if err != nil || len(raw) > MaxBody {
		return Result{}, ErrMessage
	}
	client, err := newHTTPClient()
	if err != nil {
		return Result{}, notStarted(err)
	}
	key, attempt := m.IdempotencyKey, 0
	var deliveryPlan plan
	if durable {
		db := ledgerDB()
		if campaign {
			if err := CampaignProviderCooldown(ctx, db); err != nil {
				return Result{}, err
			}
		}
		deliveryPlan, err = begin(ctx, db, cfg, m.DispatchKey, m.MessageID, req, raw, m.BeforeDispatch, m.NoRetryAfterRejection)
		if err != nil {
			return Result{}, err
		}
		if deliveryPlan.done != nil {
			return *deliveryPlan.done, nil
		}
		raw, key, attempt = deliveryPlan.payload, deliveryPlan.key, deliveryPlan.attempt
	}
	result, state, code, err := post(ctx, client, cfg, raw, key)
	if durable {
		var limit *LimitError
		if campaign && errors.As(err, &limit) {
			if saveErr := persistCampaignLimit(ledgerDB(), m.DispatchKey, attempt, key, limit, deliveryPlan.replay); saveErr != nil {
				return Result{}, errors.Join(err, notStarted(ErrStorage))
			}
			return Result{}, err
		}
		if deliveryPlan.replay && state == "rejected" {
			state, err = "unknown", ErrUncertain
		}
		if ledgerErr := finish(ledgerDB(), m.DispatchKey, attempt, key, state, result.ID, code); ledgerErr != nil && err == nil {
			// Accepted but not recorded: a recovery replays the same key and bytes.
			return result, nil
		}
	}
	return result, err
}

func post(ctx context.Context, client *http.Client, cfg config, raw []byte, key string) (Result, string, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return Result{}, "", "", notStarted(err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Idempotency-Key", key)
	// Last check before any byte leaves the process: deployment ceiling and
	// the owner's live switch. A switch turned off after loadConfig stops here
	// as not started, so the ledger keeps its attempt, key and state unchanged.
	if err := outboundpolicy.RequireHTTPS(); err != nil {
		return Result{}, "", "", err
	}
	if !ownerOn() {
		return Result{}, "", "", notStarted(ErrDisabled)
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, "unknown", "network", ErrUncertain
	}
	defer resp.Body.Close()
	if resp.Header.Get("X-Resend-Daily-Quota") != "" || resp.Header.Get("X-Resend-Monthly-Quota") != "" {
		if err := ObserveCampaignQuota(ctx, ledgerDB(), resp.Header); err != nil {
			g.Log().Warning(ctx, "could not save HTTPS mail quota observation")
		}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	code := "http_" + strconv.Itoa(resp.StatusCode)
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		var out struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(body, &out) != nil || out.ID == "" || len(out.ID) > 200 {
			return Result{}, "unknown", code, ErrUncertain
		}
		return Result{ID: out.ID}, "accepted", "", nil
	case resp.StatusCode == http.StatusTooManyRequests:
		if limit := responseLimit(resp.Header, body, ledgerNow()); limit != nil {
			return Result{}, "rejected", limit.Kind, limit
		}
		return Result{}, "unknown", code, ErrUncertain
	case resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusConflict:
		// 409 is an idempotency-key collision whose original outcome is unknown.
		return Result{}, "rejected", code, fmt.Errorf("%w（HTTP %d）", ErrRejected, resp.StatusCode)
	default:
		return Result{}, "unknown", code, ErrUncertain
	}
}

// ledgerDB is a test seam over the default database.
var ledgerDB = func() gdb.DB { return g.DB() }

// endpoint is a test seam over Endpoint.
var endpoint = Endpoint
