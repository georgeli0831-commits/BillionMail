package outreach

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	amandaTTL            = 10 * time.Minute
	maxPersonalizedBytes = 768 << 10
)

var (
	ErrSelection      = errors.New("名单状态已变化，请核对退订、禁联或待确认的记录，再重新审核")
	ErrRequest        = errors.New("请先核对本批收件人和邮件内容")
	amandaPlaceholder = regexp.MustCompile(`(?i)\{\{\s*(?:contact|company)\s*\}\}`)
)

type AmandaLookup struct {
	ReviewIDs []int64 `json:"review_ids,omitempty"`
	ReviewID  int64   `json:"review_id"`
}

// AmandaPersonalized contains the exact, editable text reviewed for one
// address. It cannot override identity, envelope recipients or footer.
type AmandaPersonalized struct {
	Recipient string `json:"recipient"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
}

type AmandaDraft struct {
	ResumeOnly    bool                 `json:"resume_only,omitempty"`
	Channel       string               `json:"channel,omitempty"`
	StopAt        int64                `json:"stop_at,omitempty"`
	Variants      []string             `json:"variants,omitempty"`
	Tracking      bool                 `json:"tracking,omitempty"`
	SendAt        int64                `json:"send_at,omitempty"`
	Design        *outreachsmtp.Design `json:"design,omitempty"`
	ReviewIDs     []int64              `json:"review_ids,omitempty"`
	ReviewID      int64                `json:"review_id"`
	Recipients    []string             `json:"recipients"`
	Subject       string               `json:"subject"`
	Body          string               `json:"body"`
	BatchReviewed bool                 `json:"batch_reviewed"`
	Personalized  []AmandaPersonalized `json:"personalized,omitempty"`
}

type AmandaConfirm struct {
	AmandaDraft
	Fingerprint string `json:"fingerprint"`
	Confirmed   bool   `json:"confirmed"`
	Index       *int   `json:"index"`
}

type AmandaReceipt struct {
	DeliverySignals
	// Ledger times for checking an active run. Never take these from a client.
	startedAt, finishedAt int64
	FailureReason         string `json:"failure_reason,omitempty"`
	Channel               string `json:"channel,omitempty"`
	Tracking              bool   `json:"tracking,omitempty"`
	IntervalSeconds       int    `json:"interval_seconds,omitempty"`
	NextSendAt            int64  `json:"next_send_at,omitempty"`
	SentAt                int64  `json:"sent_at,omitempty"`
	Recipient             string `json:"recipient"`
	Reference             string `json:"reference"`
	State                 string `json:"state"`
}

func (r AmandaReceipt) accepted() bool {
	return r.State == "accepted" && r.SentAt > 0 && r.Reference != ""
}

type AmandaStatus struct {
	IntervalSeconds   int             `json:"interval_seconds"`
	NextSendAt        int64           `json:"next_send_at"`
	BatchPaused       bool            `json:"batch_paused"`
	Bounce24h         int             `json:"bounce_24h"`
	PauseReason       string          `json:"pause_reason"`
	PauseVersion      int64           `json:"pause_version"`
	DirectMailReady   bool            `json:"directmail_ready,omitempty"`
	DirectMailFrom    string          `json:"directmail_from,omitempty"`
	TrackingAvailable bool            `json:"tracking_available"`
	CanSetLimit       bool            `json:"can_set_limit"`
	CustomLimit       int             `json:"custom_limit"`
	Sender            string          `json:"sender"`
	DisplayName       string          `json:"display_name"`
	ReplyTo           string          `json:"reply_to"`
	Company           string          `json:"company"`
	PostalAddress     string          `json:"postal_address"`
	BlockReason       string          `json:"block_reason"`
	Enabled           bool            `json:"enabled"`
	DailyLimit        int             `json:"daily_limit"`
	Remaining         int             `json:"remaining"`
	Receipts          []AmandaReceipt `json:"receipts"`
}

type AmandaPreview struct {
	ResumeOnly           bool                 `json:"resume_only,omitempty"`
	MissingSubscriptions []int                `json:"missing_subscriptions,omitempty"`
	Channel              string               `json:"channel,omitempty"`
	StopAt               int64                `json:"stop_at,omitempty"`
	Variants             []string             `json:"variants,omitempty"`
	TrackedSlots         *[]int               `json:"tracked_slots,omitempty"`
	Tracking             bool                 `json:"tracking,omitempty"`
	LastSentAt           []int64              `json:"last_sent_at"`
	SendAt               int64                `json:"send_at,omitempty"`
	Design               *outreachsmtp.Design `json:"design,omitempty"`
	ReviewIDs            []int64              `json:"review_ids,omitempty"`
	AmandaStatus
	ReviewID     int64                `json:"review_id"`
	Fingerprint  string               `json:"fingerprint"`
	ExpiresAt    int64                `json:"expires_at"`
	Recipients   []string             `json:"recipients"`
	Subject      string               `json:"subject"`
	Body         string               `json:"body"`
	Footer       string               `json:"footer"`
	Personalized []AmandaPersonalized `json:"personalized,omitempty"`
}

type amandaService struct {
	wait        func(context.Context, time.Duration) error
	direct      func(context.Context, outreachsmtp.Message) error
	directReady func() bool
	now         func() time.Time
	send        func(context.Context, outreachsmtp.Message) error
}

func liveAmanda() amandaService {
	return amandaService{now: time.Now, directReady: outreachsmtp.DirectMailEnabled,
		direct: func(ctx context.Context, msg outreachsmtp.Message) error {
			return outreachsmtp.SendDirectMail(ctx, brokerhttp.DialDirectMail, msg)
		},
		send: func(ctx context.Context, msg outreachsmtp.Message) error {
			return outreachsmtp.SendAmanda(ctx, brokerhttp.DialAmanda, msg)
		}}
}

func AmandaStatusFor(ctx context.Context, db gdb.DB, actor int64, in AmandaLookup) (AmandaStatus, error) {
	return liveAmanda().status(ctx, db, actor, in)
}
func PreviewAmanda(ctx context.Context, db gdb.DB, actor int64, in AmandaDraft) (AmandaPreview, error) {
	return liveAmanda().preview(ctx, db, actor, in)
}
func DispatchAmanda(ctx context.Context, db gdb.DB, actor int64, in AmandaConfirm) (AmandaReceipt, error) {
	return liveAmanda().dispatch(ctx, db, actor, in)
}

func (s amandaService) status(ctx context.Context, db gdb.DB, actor int64, in AmandaLookup) (AmandaStatus, error) {
	var out AmandaStatus
	err := s.transaction(ctx, db, actor, in, func(_ context.Context, _ gdb.TX, a amandaSnapshot) error {
		out = a.status
		out.applyBatchPause()
		return nil
	})
	return out, safe(err)
}

func (s amandaService) preview(ctx context.Context, db gdb.DB, actor int64, in AmandaDraft) (AmandaPreview, error) {
	var p AmandaPreview
	err := s.transaction(ctx, db, actor, in.lookup(), func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if in.SendAt != 0 {
			if !validScheduleTime(a.now, in.SendAt) {
				return ErrScheduleTime
			}
			a.projectQuota(in.SendAt)
		}
		var e error
		p, _, _, e = a.reviewDraft(ctx, tx, in, nil, a.now.Add(amandaTTL).Unix())
		return e
	})
	if err != nil {
		return AmandaPreview{}, safe(err)
	}
	return p, nil
}

func validAmandaText(subject, body string, template bool) bool {
	return len(body) <= 32000 && validText(subject, 1, 160, false) && validText(body, 1, 32000, true) &&
		strings.TrimSpace(subject) == subject && strings.TrimSpace(body) == body &&
		(template || (!amandaPlaceholder.MatchString(subject) && !amandaPlaceholder.MatchString(body)))
}

func validateDraft(in AmandaDraft) error {
	if in.ReviewID <= 0 || len(in.Recipients) < 1 || len(in.Recipients) > bulkmail.MaxAmandaRecipients {
		return ErrSelection
	}
	if !in.validCampaign() || !in.BatchReviewed || (in.Tracking && in.Design == nil) {
		return ErrRequest
	}
	if !in.Design.Valid() || !validAmandaText(in.Subject, in.Body, in.Personalized != nil) {
		return outreachsmtp.ErrMessage
	}
	for _, v := range in.Recipients {
		if !outreachsmtp.ValidAmandaRecipient(v) {
			return ErrSelection
		}
	}
	// Omission keeps existing uniform drafts. An explicit empty or partial
	// array must never silently fall back to the shared template.
	if in.Personalized != nil {
		if len(in.Personalized) != len(in.Recipients) {
			return ErrSelection
		}
		for i, item := range in.Personalized {
			if item.Recipient != in.Recipients[i] {
				return ErrSelection
			}
			if !validAmandaText(item.Subject, item.Body, false) {
				return outreachsmtp.ErrMessage
			}
		}
		raw, err := json.Marshal(in.Personalized)
		if err != nil || len(raw) > maxPersonalizedBytes {
			return outreachsmtp.ErrMessage
		}
	}
	return nil
}

// The proof commits to the ordered recipients, private consent records,
// credentials and the identity and content shown to the owner. An enabled
// proof stays valid as its own submissions consume the day's remaining quota.
func (a amandaSnapshot) reviewDraft(ctx context.Context, tx gdb.TX, in AmandaDraft, prefix []string, expiry int64) (AmandaPreview, []string, []bulkmail.Consent, error) {
	var empty AmandaPreview
	if err := validateDraft(in); err != nil {
		return empty, nil, nil, err
	}
	if in.expired(a.now) {
		return empty, nil, nil, errCampaignWindow
	}
	if in.Tracking && !a.status.TrackingAvailable {
		return empty, nil, nil, ErrPaused
	}
	index := len(prefix)
	var emails []string
	var history []bulkmail.History
	var err error
	// Scheduled creation and the worker recheck the same owner release as
	// preview. Immediate sends and DirectMail keep the strict history gate.
	if in.SendAt > 0 && in.Channel == "" && a.status.CanSetLimit && !a.status.BatchPaused &&
		a.status.Sender == outreachsmtp.AmandaEmail && a.resumedThrough > 0 {
		emails, history, err = bulkmail.CheckRescheduledHistoryTx(ctx, tx, a.review, in.Recipients, prefix, a.actor, a.status.Sender, a.resumedThrough)
	} else {
		emails, history, err = bulkmail.CheckDirectHistoryTx(ctx, tx, a.review, in.Recipients, prefix)
	}
	if err != nil {
		return empty, nil, nil, ErrSelection
	}
	seen := make(map[string]bool)
	for _, r := range a.status.Receipts {
		if in.ResumeOnly || !r.accepted() {
			seen[r.Recipient] = true
		}
	}
	for _, address := range in.Recipients[index:] {
		if seen[address] {
			return empty, nil, nil, ErrSelection
		}
	}
	current, err := amandaConsentSnapshot(ctx, tx, emails)
	if err != nil {
		return empty, nil, nil, err
	}
	grants := make([]bulkmail.Consent, len(emails))
	for i, address := range emails {
		grant, recorded := current[address]
		if recorded && (!grant.Granted() || grant.Reference == "" || grant.RecordedBy <= 0 || grant.OccurredAt <= 0 || grant.OccurredAt > a.now.Unix()) {
			return empty, nil, nil, ErrSelection
		}
		grants[i] = grant
	}
	p := AmandaPreview{ResumeOnly: in.ResumeOnly, Tracking: in.Tracking, SendAt: in.SendAt, Design: in.Design, AmandaStatus: a.status, ReviewIDs: in.ReviewIDs, ReviewID: in.ReviewID, Subject: in.Subject, Body: in.Body, Recipients: in.Recipients,
		Personalized: in.Personalized, Footer: outreachsmtp.AmandaFooter("[个人退订链接，发送时生成]"), ExpiresAt: expiry}
	in.campaignPreview(&p, grants)
	p.applyBatchPause()
	if in.Tracking {
		slots := amandaTrackingSlots(in.Design)
		p.TrackedSlots = &slots
		p.Footer = outreachsmtp.AmandaTrackingNotice + "\n" + p.Footer
	}
	if p.Enabled && len(emails)-index > p.Remaining {
		p.Enabled = false
		p.BlockReason = "今日额度不足，请减少勾选数量。"
	}
	fields := []any{a.actor, in, expiry, p.Sender, p.DisplayName, p.ReplyTo, p.Company, p.PostalAddress, p.Footer, p.Enabled, p.DailyLimit, a.limitVersion, a.box.credential, a.box.limits, grants}
	// Invalidate all pre-pause approvals, including those held by other
	// browser tabs or already-claimed schedules. Never replay after release.
	if a.resumedThrough > 0 {
		fields = append(fields, "batch-resume", a.resumedThrough)
	}
	if in.Channel == directMail {
		fields = append(fields, p.DirectMailFrom, p.DirectMailReady)
	}
	if p.TrackedSlots != nil {
		fields = append(fields, *p.TrackedSlots)
	}
	// Keep previously scheduled first contacts valid. For repeats commit to
	// the counts as well as timestamps, including two sends in one second.
	p.LastSentAt = make([]int64, len(history))
	repeat := false
	for i, h := range history {
		p.LastSentAt[i] = h.LastSentAt
		repeat = repeat || h.PositiveSend
	}
	if repeat {
		fields = append(fields, history)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return empty, nil, nil, ErrPreview
	}
	p.Fingerprint = signReview(raw, "amanda-owner-batch", expiry)
	if p.Fingerprint == "" {
		return empty, nil, nil, outreachsmtp.ErrCredential
	}
	return p, emails, grants, nil
}

func amandaReference(proof string, index int) string {
	id := sha256.Sum256([]byte(proof + ":" + strconv.Itoa(index)))
	return "ws-" + hex.EncodeToString(id[:16])
}

// The immediate endpoint accepts one envelope and cannot consume a scheduled approval.
func (s amandaService) dispatch(ctx context.Context, db gdb.DB, actor int64, c AmandaConfirm) (AmandaReceipt, error) {
	if c.SendAt != 0 {
		return AmandaReceipt{}, ErrPreview
	}
	return s.dispatchOne(ctx, db, actor, c, nil)
}

// Only a claimed, encrypted schedule can supply a delayed authorization.
// All policy, history, proof, quota and receipt checks are shared with manual dispatch.
func (s amandaService) dispatchOne(ctx context.Context, db gdb.DB, actor int64, c AmandaConfirm, job *scheduledJob) (AmandaReceipt, error) {
	var empty AmandaReceipt
	if !c.Confirmed || len(c.Recipients) > bulkmail.MaxAmandaRecipients || c.Index == nil || *c.Index < 0 || *c.Index >= len(c.Recipients) || len(c.Fingerprint) > 96 {
		return empty, ErrPreview
	}
	index := *c.Index
	var msg outreachsmtp.Message
	var r Receipt
	var interval int
	var next int64
	err := s.transaction(ctx, db, actor, c.lookup(), func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		// The first submission needs a fresh preview. Later positions also
		// require a contiguous ledger prefix bound to that exact preview.
		var expiry, deadline int64
		var err error
		if job == nil {
			if c.SendAt != 0 {
				return ErrPreview
			}
			expiry, deadline, err = a.status.manualWindow(c.Fingerprint, index, a.now)
		} else {
			if !activeInboxOwner(ctx, db, actor) {
				return ErrPermission
			}
			expiry, deadline, err = job.admit(ctx, tx, actor, c, a.now)
		}
		if err != nil {
			return err
		}
		if c.expired(a.now) {
			return errCampaignWindow
		}
		if !a.status.Enabled || a.status.BatchPaused {
			return ErrPaused
		}
		prefix, skipped, err := checkedPrefix(a.status.Receipts, c.Fingerprint, c.Recipients[:index])
		if err != nil || (job != nil && job.skipped != skipped) {
			return ErrPreview
		}
		p, emails, _, err := a.reviewDraft(ctx, tx, c.AmandaDraft, prefix, expiry)
		if err != nil {
			return err
		}
		if !p.Enabled || !hmac.Equal([]byte(p.Fingerprint), []byte(c.Fingerprint)) {
			return ErrPreview
		}
		// Read the last finished attempt while holding both the policy and
		// pacing locks. No reservation, token, or SMTP call on an early request.
		interval, next = a.status.IntervalSeconds, a.status.NextSendAt
		if next > a.now.Unix() {
			return errBatchInterval
		}
		r = Receipt{Reference: amandaReference(p.Fingerprint, index), Mailbox: p.Sender, Name: a.box.name, Company: p.Company, PostalAddress: p.PostalAddress}
		sourceID := a.sources[emails[index]]
		if sourceID < 1 {
			return ErrSelection
		}
		evidenceFields := map[string]any{"amanda_review_id": sourceID, "delivery_address": p.Recipients[index], "position": index, "batch_reviewed": true, "confirmed": true, "batch_size": len(emails), "step": 1}
		if c.Tracking {
			evidenceFields["tracking"] = true
		}
		if c.ResumeOnly {
			evidenceFields["resume_only"] = true
		}
		if c.Channel == directMail {
			evidenceFields["channel"] = directMail
			evidenceFields["wire_from"] = outreachsmtp.DirectMailFrom
		}
		if len(p.Variants) > 0 {
			evidenceFields["campaign_id"] = amandaReference(p.Fingerprint, 0)
			evidenceFields["variant"] = p.Variants[index]
		}
		evidence, err := json.Marshal(evidenceFields)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if c.expired(now) {
			return errCampaignWindow
		}
		if now.Unix() < c.SendAt || (deadline != 0 && now.Unix() >= deadline) || now.Add(40*time.Second).Truncate(24*time.Hour) != a.now.Truncate(24*time.Hour) {
			return ErrPreview
		}
		email := emails[index]
		_, domain, _ := strings.Cut(email, "@")
		link, err := reserveAttempt(ctx, db, tx, r, email, domain, actor, now, 0, evidence)
		if err != nil {
			return err
		}
		subject, body := p.Subject, p.Body
		if p.Personalized != nil {
			subject, body = p.Personalized[index].Subject, p.Personalized[index].Body
		}
		msg = outreachsmtp.Message{Design: p.Design, Reference: r.Reference, Email: p.Sender, Name: r.Name, Credential: a.box.credential, To: p.Recipients[index], Subject: subject, Body: body, Company: p.Company, PostalAddress: p.PostalAddress, UnsubscribeURL: link}
		if c.Channel == directMail {
			msg.Credential = ""
		}
		if p.Tracking {
			if err := trackAmanda(ctx, tx, &msg, now); err != nil {
				return err
			}
		}
		return recordOutbound(ctx, tx, actor, r.Reference, msg, now.Unix())
	})
	if errors.Is(err, errBatchInterval) {
		return AmandaReceipt{NextSendAt: next, IntervalSeconds: interval}, err
	}
	if err != nil {
		return empty, safe(err)
	}
	// After commit even a lost SMTP result is returned as a non-retryable receipt.
	send := func(ctx context.Context, m outreachsmtp.Message) error {
		if c.expired(s.now()) {
			return errCampaignWindow
		}
		if c.Channel == directMail {
			if s.direct == nil || s.directReady == nil || !s.directReady() {
				return outreachsmtp.ErrDisabled
			}
			return s.direct(ctx, m)
		}
		return s.send(ctx, m)
	}
	done, deliveryErr := (service{send: send, now: s.now}).deliver(ctx, db, actor, r, msg)
	return AmandaReceipt{Recipient: msg.To, Reference: done.Reference, State: done.State,
		FailureReason: failureReason(deliveryErr), Tracking: c.Tracking, Channel: c.Channel,
		IntervalSeconds: interval, NextSendAt: ceilSecond(s.now()) + int64(interval)}, nil
}

func (s amandaService) transaction(ctx context.Context, db gdb.DB, actor int64, lookup AmandaLookup, fn func(context.Context, gdb.TX, amandaSnapshot) error) error {
	return s.withPolicy(ctx, db, actor, lookup, false, fn)
}

func (s amandaService) withPolicy(ctx context.Context, db gdb.DB, actor int64, lookup AmandaLookup, exclusive bool, fn func(context.Context, gdb.TX, amandaSnapshot) error) error {
	if actor <= 0 || db == nil || !lookup.valid() || gdb.TXFromCtx(ctx, db.GetGroup()) != nil {
		return ErrUnavailable
	}
	if !suppression.Enabled() || suppression.ValidateConfig() != nil {
		return outreachsmtp.ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// Opt-outs and hard bounces must take the exclusive policy lock first.
		// Never upgrade a shared lock after taking the pacing lock.
		if exclusive {
			if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
				return err
			}
		}
		if err := lockDelivery(ctx, tx); err != nil {
			return err
		}
		a := amandaSnapshot{now: s.now().UTC(), actor: actor}
		if err := a.load(ctx, tx, lookup); err != nil {
			return err
		}
		if a.status.CanSetLimit {
			a.status.DirectMailFrom = outreachsmtp.DirectMailFrom
			a.status.DirectMailReady = s.directReady != nil && s.direct != nil && s.directReady()
		}
		return fn(ctx, tx, a)
	})
}
