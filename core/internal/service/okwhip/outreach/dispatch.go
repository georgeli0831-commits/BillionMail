// Package outreach reserves one manually reviewed Workspace submission.
// There is no scheduler loop, background retry, or fallback to another sender.
package outreach

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/crypto/hkdf"
)

type Input struct {
	Candidate   outreachpolicy.Candidate `json:"candidate"`
	Subject     string                   `json:"subject"`
	Body        string                   `json:"body"`
	Fingerprint string                   `json:"fingerprint"`
	Confirmed   bool                     `json:"confirmed"`
}

type Receipt struct {
	Reference     string `json:"reference"`
	State         string `json:"state"`
	Mailbox       string `json:"mailbox"`
	Name          string `json:"name"`
	Company       string `json:"company"`
	PostalAddress string `json:"postal_address"`
	Fingerprint   string `json:"fingerprint"`
	Step          int    `json:"step"`
	DailyLimit    int    `json:"daily_limit"`
	ExpiresAt     int64  `json:"expires_at"`
}

const companyEnv = "BILLIONMAIL_OKWHIP_OUTREACH_COMPANY"
const lifetime = 5 * time.Minute

var (
	ErrUnavailable = errors.New("暂时无法核验发送记录，请勿重发")
	ErrPermission  = errors.New("此邮箱缺少有效的明确营销许可，公开网页不能代替许可")
	ErrPreview     = errors.New("请重新预览并确认这封邮件，内容、发件设置或许可可能已变化")
	ErrPaused      = errors.New("线路或发件邮箱已暂停，请检查邮件总览")
	ErrQuota       = errors.New("没有满足当天限额且已启用的发件邮箱")
	ErrTiming      = errors.New("未到当地工作时间、跟进日期或两封邮件的最小间隔")
	ErrStopped     = errors.New("已收到反馈、达到三封上限或上一次投递仍待核对")
	ErrCompany     = errors.New("未配置已核实的运营主体及企业邮寄地址")
)

// PublicError never forwards a database, SMTP or user-provided error string.
func PublicError(err error) string {
	if err == nil {
		return ""
	}
	return safe(err).Error()
}

func safe(err error) error {
	if err == nil {
		return nil
	}
	if suppression.IsSuppressed(err) {
		return outreachpolicy.ErrSuppressed
	}
	for _, allowed := range []error{
		errBatchInterval, errPaceInput, errPauseChanged, errCampaignWindow, ErrScheduleTime, ErrScheduleChanged, ErrScheduleOverlap, errPlan, ErrPreferenceInput, ErrPreferenceChanged, ErrPreferenceUnavailable,
		ErrComposeDraftInput, ErrComposeDraftChanged, ErrAIUnavailable, ErrAIDraft, ErrAIRunning,
		ErrGroupInput, ErrGroupName, ErrGroupChanged, ErrGroupCapacity, ErrProfileInput, ErrProfileConflict,
		ErrSelection, ErrRequest, ErrUnavailable, ErrPermission, ErrPreview, ErrPaused, ErrQuota, ErrTiming, ErrStopped, ErrCompany,
		outreachpolicy.ErrBusiness, outreachpolicy.ErrCategory, outreachpolicy.ErrEvidence, outreachpolicy.ErrDomain, outreachpolicy.ErrSuppressed,
		outreachsmtp.ErrDisabled, outreachsmtp.ErrCredential, outreachsmtp.ErrIdentity, outreachsmtp.ErrMessage,
		outreachsmtp.ErrTransport, outreachsmtp.ErrAuth, outreachsmtp.ErrRejected, outreachsmtp.ErrRecipientRejected, outreachsmtp.ErrUnknown, outreachsmtp.ErrHardBounce,
		outreachsmtp.ErrAliFrequency, outreachsmtp.ErrAliSpam,
	} {
		if errors.Is(err, allowed) {
			return allowed
		}
	}
	return ErrUnavailable
}

type service struct {
	now      func() time.Time
	settings func() (mailprovider.SettingsView, error)
	send     func(context.Context, outreachsmtp.Message) error
}

func live() service {
	return service{time.Now, mailprovider.GetSettings, func(ctx context.Context, msg outreachsmtp.Message) error {
		return outreachsmtp.Send(ctx, brokerhttp.DialOutreachSMTP, msg)
	}}
}

// Preview and Dispatch are owner-only operations. The HTTP layer must
// authenticate the owner and derive actor from its session, never the request.
func Preview(ctx context.Context, db gdb.DB, actor int64, in Input) (Receipt, error) {
	return live().run(ctx, db, actor, in, false)
}

func Dispatch(ctx context.Context, db gdb.DB, actor int64, in Input) (Receipt, error) {
	return live().run(ctx, db, actor, in, true)
}

func validText(s string, min, max int, multiline bool) bool {
	if len(s) > max*utf8.UTFMax || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max || utf8.RuneCountInString(strings.TrimSpace(s)) < min {
		return false
	}
	if multiline {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	for _, r := range s {
		if !(multiline && r == '\n') && !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func validate(in Input) (string, string, error) {
	c := in.Candidate
	if !validText(in.Subject, 1, 160, false) || !validText(in.Body, 1, 32000, true) {
		return "", "", outreachsmtp.ErrMessage
	}
	if !validText(c.Country, 1, 64, false) || !validText(c.State, 0, 64, false) || !validText(c.Category, 1, 256, false) {
		return "", "", outreachpolicy.ErrEvidence
	}
	domain, err := outreachpolicy.Validate(c)
	if err != nil {
		return "", "", err
	}
	email, err := suppression.Normalize("email", c.Email)
	if err != nil {
		return "", "", outreachpolicy.ErrBusiness
	}
	return email, domain, nil
}

// Bind every reviewed field, owner, selected mailbox, encrypted credential,
// current consent evidence and sequence step. A token is valid for five minutes.
func fingerprint(actor int64, in Input, r Receipt, box mailbox, grant bulkmail.Consent) string {
	in.Fingerprint = ""
	in.Confirmed = false
	r.Reference = ""
	r.Fingerprint = ""
	raw, _ := json.Marshal([]any{actor, in, r, box.credential, box.activated, box.limits, grant})
	return signReview(raw, "workspace", r.ExpiresAt)
}

func signReview(raw []byte, scope string, expires int64) string {
	// Domain separation from the key used by the existing AES-GCM vault.
	root, err := base64.StdEncoding.Strict().DecodeString(os.Getenv(outreachsmtp.KeyEnv))
	defer clear(root)
	if err != nil || len(root) != 32 || [32]byte(root) == [32]byte{} {
		return ""
	}
	var key [sha256.Size]byte
	defer clear(key[:])
	if _, err := io.ReadFull(hkdf.New(sha256.New, root, nil, []byte("okwhip:"+scope+":preview-hmac:v1")), key[:]); err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("okwhip:" + scope + ":preview:v1\x00"))
	mac.Write(raw)
	return strconv.FormatInt(expires, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func proofExpiry(token string, now time.Time) (int64, error) {
	return checkExpiry(token, now, lifetime)
}

func checkExpiry(token string, now time.Time, ttl time.Duration) (int64, error) {
	stamp, digest, ok := strings.Cut(token, ".")
	expiry, err := strconv.ParseInt(stamp, 10, 64)
	if !ok || len(digest) != 64 || err != nil || expiry <= now.Unix() || expiry > now.Add(ttl).Unix() {
		return 0, ErrPreview
	}
	return expiry, nil
}

func deployEnabled() bool {
	return os.Getenv(outreachsmtp.EnabledEnv) == "true" && brokerhttp.Enabled() &&
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") == "true" &&
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE") != "" &&
		!mailprovider.ABTestRestricted() && unsubscribe.Enabled() && unsubscribe.ValidateConfig() == nil &&
		strings.TrimSuffix(os.Getenv(unsubscribe.PublicOriginEnv), "/") == "https://console.okwhipwholesale.com"
}

func (s service) run(ctx context.Context, db gdb.DB, actor int64, in Input, commit bool) (Receipt, error) {
	var empty Receipt
	if actor <= 0 || db == nil || commit != in.Confirmed || commit != (in.Fingerprint != "") || len(in.Fingerprint) > 96 {
		return empty, ErrPreview
	}
	email, domain, err := validate(in)
	if err != nil {
		return empty, err
	}
	if !suppression.Enabled() || suppression.ValidateConfig() != nil || !outreachsmtp.KeyReady() || commit && !deployEnabled() {
		return empty, outreachsmtp.ErrDisabled
	}
	// A surrounding transaction could allow SMTP before the real commit.
	if gdb.TXFromCtx(ctx, db.GetGroup()) != nil {
		return empty, ErrUnavailable
	}
	reserveCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var r Receipt
	var msg outreachsmtp.Message
	err = db.Transaction(reserveCtx, func(ctx context.Context, tx gdb.TX) error {
		if err := lock(ctx, tx, domain); err != nil {
			return err
		}
		now := s.now().UTC()
		expiry := now.Add(lifetime).Unix()
		if commit {
			var e error
			expiry, e = proofExpiry(in.Fingerprint, now)
			if e != nil {
				return e
			}
		}
		if err := suppression.CheckTx(ctx, tx, email); err != nil {
			return err
		}
		grants, err := bulkmail.LookupConsentTx(ctx, tx, []string{email})
		if err != nil {
			return err
		}
		grant := grants[email]
		if !grant.Granted() || grant.RecordedBy <= 0 || grant.OccurredAt > now.Unix() || grant.Reference == "" {
			return ErrPermission
		}
		step, err := checkHistory(ctx, tx, in.Candidate.State, email, domain, now)
		if err != nil {
			return err
		}
		box, err := selectMailbox(ctx, tx, now)
		if err != nil {
			return err
		}
		settings, err := s.settings()
		company := strings.TrimSpace(os.Getenv(companyEnv))
		if err != nil || !validText(company, 2, 200, false) || !validText(settings.PostalAddress, 10, 600, true) {
			return ErrCompany
		}
		r = Receipt{State: "preview", Mailbox: box.email, Name: box.name, Company: company, PostalAddress: settings.PostalAddress,
			Step: step, DailyLimit: box.limit, ExpiresAt: expiry}
		r.Fingerprint = fingerprint(actor, in, r, box, grant)
		if r.Fingerprint == "" {
			return outreachsmtp.ErrCredential
		}
		id := sha256.Sum256([]byte(r.Fingerprint))
		r.Reference = "ws-" + hex.EncodeToString(id[:16])
		if !commit {
			return nil
		}
		if !hmac.Equal([]byte(r.Fingerprint), []byte(in.Fingerprint)) {
			return ErrPreview
		}
		if !deployEnabled() {
			return outreachsmtp.ErrDisabled
		}
		// Do not admit a slow confirmation into the next UTC quota day or
		// past the recipient's work window. SMTP has a 40-second deadline.
		end := s.now().UTC().Add(40 * time.Second)
		if end.Truncate(24*time.Hour) != now.Truncate(24*time.Hour) || !outreachpolicy.Window(in.Candidate.State, end) {
			return ErrTiming
		}
		link, err := reserve(ctx, db, tx, r, in, grant, email, domain, actor, now)
		if err != nil {
			return err
		}
		msg = outreachsmtp.Message{Reference: r.Reference, Email: r.Mailbox, Name: r.Name, Credential: box.credential, To: email,
			Subject: in.Subject, Body: in.Body, Company: r.Company, PostalAddress: r.PostalAddress, UnsubscribeURL: link}
		return nil
	})
	if err != nil {
		return empty, safe(err)
	}
	if !commit {
		return r, nil
	}

	// The sending row and U2 token are committed before any external I/O.
	// A process crash leaves a durable hold, never a retryable queue item.
	return s.deliver(ctx, db, actor, r, msg)
}

func (s service) deliver(ctx context.Context, db gdb.DB, actor int64, r Receipt, msg outreachsmtp.Message) (Receipt, error) {
	r.Fingerprint = ""
	// A tab disconnect cannot interrupt an already committed submission.
	// Cancellation before the transaction commits is still respected.
	sendCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	err := s.send(sendCtx, msg)
	stop()
	r.State = "accepted"
	if err != nil {
		r.State = "rejected"
		if errors.Is(err, outreachsmtp.ErrUnknown) || safe(err) == ErrUnavailable {
			r.State = "unknown"
			err = outreachsmtp.ErrUnknown
		}
	}
	if finish(db, r, actor, s.now().UTC(), err) != nil {
		r.State = "unknown"
		return r, outreachsmtp.ErrUnknown
	}
	return r, safe(err)
}
