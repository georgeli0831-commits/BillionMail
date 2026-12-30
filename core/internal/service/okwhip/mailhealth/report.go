package mailhealth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	Resend            = "resend"
	Outreach          = "outreach"
	complaintPause    = "收到投诉，需人工恢复"
	bouncePause       = "最近最多 50 封硬退信率超过 2%"
	optOutPause       = "今日退订率超过 3%"
	amandaOptOutPause = "今日退订率超过 50%"
	authPause         = "SMTP 认证失败，请更新凭据并重新启用"
)

var ErrHeld = errors.New("mail delivery paused")
var ErrInvalid = errors.New("invalid mail operation")

type Row struct {
	Line          string `json:"line"`
	Mailbox       string `json:"mailbox"`
	SentToday     int    `json:"sent_today"`
	DailyLimit    int    `json:"daily_limit"`
	Sent7d        int    `json:"sent_7d"`
	Bounce7d      int    `json:"bounce_7d"`
	Unsubscribe7d int    `json:"unsubscribe_7d"`
	Replies7d     int    `json:"replies_7d"`
	Paused        string `json:"paused"`
	BounceWarning string `json:"bounce_warning,omitempty"`
	// Only administrator status responses include the acknowledgement
	// version. The read-only summary never exposes event identifiers.
	PauseVersion string `json:"pause_version,omitempty"`
	feedbackID   int64
	auditID      int64
}

func (r Row) version() string {
	if r.feedbackID == 0 && r.auditID == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d", r.feedbackID, r.auditID)
}

type Report struct {
	Rows          []Row `json:"rows"`
	FeedbackReady bool  `json:"feedback_ready"`
}

type Box struct {
	Provider  string `json:"provider"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	Limits    []int  `json:"limits"`
	Active    bool   `json:"active"`
	custom    int
	activated int64
}

func (b Box) isAmandaAliyun() bool {
	return b.Provider == outreachsmtp.ProviderAliyun && !b.Active && b.Name == "Amanda" && b.Email == outreachsmtp.AmandaEmail
}

func (b Box) limit(now time.Time) int {
	if b.isAmandaAliyun() && outreachsmtp.AmandaEnabled() {
		if b.custom > 0 {
			return b.custom
		}
		return outreachpolicy.AmandaLimit(b.activated, now, b.Limits)
	}
	if !b.Active || b.activated <= 0 {
		return 0
	}
	return outreachpolicy.DailyLimit(time.Unix(b.activated, 0), now, b.Limits)
}
func boxes(ctx context.Context, tx gdb.TX) ([]Box, error) {
	list, err := tx.Ctx(ctx).GetAll(`SELECT email,name,limits,active,activated,credential, (SELECT daily_limit FROM okwhip_amanda_limits ORDER BY id DESC LIMIT 1) AS custom, (SELECT MIN(scheduled_at) FROM okwhip_outreach_deliveries d WHERE d.mailbox=b.email) AS first_at FROM okwhip_outreach_mailboxes b ORDER BY email`)
	if err != nil {
		return nil, err
	}
	out := make([]Box, 0, len(list))
	for _, r := range list {
		b := Box{Provider: outreachsmtp.ProviderOf(r["credential"].String()), Email: r["email"].String(), Name: r["name"].String(), Active: r["active"].Bool(), activated: r["activated"].Int64()}
		if b.Provider == outreachsmtp.ProviderAliyun {
			b.activated = r["first_at"].Int64()
			b.custom = r["custom"].Int()
		}
		if json.Unmarshal(r["limits"].Bytes(), &b.Limits) != nil || outreachpolicy.ValidateLimits(b.Limits) != nil {
			return nil, ErrInvalid
		}
		out = append(out, b)
	}
	return out, nil
}

// Seven-day attempts include accepted mail and explicit SMTP address
// rejections. Only accepted deliveries count as sent today. Today's stops
// include feedback on earlier sends. U2 and a manually reported opt-out
// on the same receipt count once. Never persist a second copy of the body.
const metricStart = receipts + `, feedback AS (
 SELECT line, reference, MAX(id) FILTER(WHERE kind='complaint') AS complaint,
 MAX(id) FILTER(WHERE kind='hard_bounce') AS hard,
 MAX(stamp) FILTER(WHERE kind='hard_bounce') AS hard_at,
 BOOL_OR(kind IN ('hard_bounce','soft_bounce','policy_rejection')) AS bounced, BOOL_OR(kind='reply') AS replied,
 MAX(id) FILTER(WHERE kind='unsubscribe') AS opt, MIN(stamp) FILTER(WHERE kind='unsubscribe') AS opt_at
 FROM okwhip_mail_feedback GROUP BY line,reference
), u2 AS (`
const optOuts = `
 SELECT CASE WHEN t.provenance='outreach' THEN 'outreach' ELSE 'resend' END AS line,
 a.task_id,a.item_id,t.recipient,MAX(a.id) AS aid,MIN(a.created_at) AS withdrawn
 FROM okwhip_unsubscribe_audit a JOIN okwhip_unsubscribe_tokens t ON t.id=a.token_id
 WHERE a.task_id>0 GROUP BY 1,a.task_id,a.item_id,t.recipient
`
const noOptOuts = `SELECT NULL::text AS line, NULL::bigint AS task_id, NULL::bigint AS item_id,
 NULL::text AS recipient, NULL::bigint AS aid, NULL::bigint AS withdrawn WHERE FALSE`
const metricEnd = `), attempts AS (
 SELECT *,TRUE AS accepted FROM sent
 UNION ALL SELECT 'outreach',d.reference,d.mailbox,d.email,d.scheduled_at,d.id,d.id,FALSE
 FROM okwhip_outreach_deliveries d JOIN feedback f ON f.line='outreach' AND d.reference=f.reference
 WHERE d.state='rejected' AND f.hard IS NOT NULL
), ranked AS (
 SELECT s.*,row_number() OVER (PARTITION BY s.line,s.mailbox ORDER BY sent_at DESC,s.reference DESC) AS pos,
 f.complaint,f.hard,f.hard_at,f.bounced,f.replied,f.opt,u.aid,LEAST(u.withdrawn,f.opt_at) AS opt_at
 FROM attempts s LEFT JOIN feedback f USING(line,reference)
 LEFT JOIN u2 u ON u.line=s.line AND u.task_id=s.task_id AND u.item_id=s.item_id AND LOWER(TRIM(u.recipient))=LOWER(TRIM(s.email))
)
SELECT line,COALESCE(mailbox,'') AS mailbox, COUNT(*) FILTER(WHERE sent_at>=? AND accepted) AS today,
 COUNT(*) FILTER(WHERE sent_at>=?) AS sent7, COUNT(*) FILTER(WHERE sent_at>=? AND bounced) AS bounced7,
 COUNT(*) FILTER(WHERE sent_at>=? AND opt_at IS NOT NULL) AS opt7, COUNT(*) FILTER(WHERE sent_at>=? AND replied) AS replies7,
 COUNT(*) FILTER(WHERE pos<=50) AS sample, COUNT(hard) FILTER(WHERE pos<=50) AS failures,
 MAX(hard) FILTER(WHERE pos<=50 AND hard_at>=?) AS latest_hard, MAX(complaint) AS complaint,
 COUNT(*) FILTER(WHERE opt_at>=?) AS opted, MAX(opt) FILTER(WHERE opt_at>=?) AS opt,
 MAX(aid) FILTER(WHERE opt_at>=?) AS audit
 FROM ranked GROUP BY GROUPING SETS ((line,mailbox),(line))`

type key struct{ line, mailbox string }

// The numerator can include today's withdrawals on older messages. In Amanda
// mode there is no rate until the channel has an accepted delivery today.
func dailyOptOutReason(amandaMode bool, opted, accepted int) string {
	if amandaMode {
		if accepted > 0 && opted > accepted/2 {
			return amandaOptOutPause
		}
	} else if 100*opted > 3*accepted {
		return optOutPause
	}
	return ""
}

// U3 can be installed before U2. Never create U2 tables on a read, and
// never ignore an incomplete migration or a missing enabled U2 ledger.
func u2Installed(ctx context.Context, tx gdb.TX) (bool, error) {
	r, err := tx.Ctx(ctx).GetOne(`SELECT to_regclass('okwhip_unsubscribe_tokens') IS NOT NULL AS tokens,
 to_regclass('okwhip_unsubscribe_audit') IS NOT NULL AS audit`)
	if err != nil {
		return false, err
	}
	installed := r["tokens"].Bool()
	if installed != r["audit"].Bool() || (!installed && unsubscribe.Enabled()) {
		return false, ErrInvalid
	}
	return installed, nil
}

func summaryTx(ctx context.Context, tx gdb.TX, now time.Time) (Report, error) {
	report := Report{FeedbackReady: feedbackConfigured()}
	zero := now.UTC().Truncate(24 * time.Hour).Unix()
	week := now.Add(-7 * 24 * time.Hour).Unix()
	hasU2, err := u2Installed(ctx, tx)
	if err != nil {
		return Report{}, err
	}
	source := optOuts
	if !hasU2 {
		source = noOptOuts
	}
	stats, err := tx.Ctx(ctx).GetAll(metricStart+source+metricEnd, zero, week, week, week, week, zero, zero, zero, zero)
	if err != nil {
		return Report{}, err
	}
	acks, err := tx.Ctx(ctx).GetAll("SELECT * FROM okwhip_mail_resumes")
	if err != nil {
		return Report{}, err
	}
	rows := map[key]*Row{}
	get := func(line, box string) *Row {
		k := key{line, box}
		if rows[k] == nil {
			rows[k] = &Row{Line: line, Mailbox: box}
			if line == Resend {
				rows[k].DailyLimit = mailprovider.ManagedCampaignDailyLimit
			}
		}
		return rows[k]
	}
	get(Resend, "")
	if configured, e := mailprovider.GetSettings(); e == nil {
		for _, id := range configured.SenderIdentities {
			get(Resend, id.Email)
		}
	}
	configured, err := boxes(ctx, tx)
	if err != nil {
		return Report{}, err
	}
	total := get(Outreach, "")
	var amanda *Row
	for _, b := range configured {
		row := get(Outreach, b.Email)
		row.DailyLimit = b.limit(now)
		total.DailyLimit += row.DailyLimit
		if b.isAmandaAliyun() {
			amanda = row
		}
	}
	// Amanda and Workspace are mutually exclusive sending modes. Keep the
	// existing per-channel UTC counters and require the exact AliMail identity.
	amandaMode := amanda != nil && outreachsmtp.AmandaEnabled()
	for _, s := range stats {
		row := get(s["line"].String(), s["mailbox"].String())
		row.SentToday = s["today"].Int()
		row.Sent7d = s["sent7"].Int()
		row.Bounce7d = s["bounced7"].Int()
		row.Unsubscribe7d = s["opt7"].Int()
		row.Replies7d = s["replies7"].Int()
		pending := func(reason string, id, audit int64) bool {
			for _, a := range acks {
				if row.Line == a["line"].String() && row.Mailbox == a["mailbox"].String() && reason == a["reason"].String() {
					return id > a["feedback_id"].Int64() || audit > a["audit_id"].Int64()
				}
			}
			return id > 0 || audit > 0
		}
		sample, failures := s["sample"].Int(), s["failures"].Int()
		var optReason string
		if row.Mailbox == "" {
			optReason = dailyOptOutReason(row.Line == Outreach && amandaMode, s["opted"].Int(), row.SentToday)
		}
		optID, auditID := s["opt"].Int64(), s["audit"].Int64()
		switch {
		case row.Mailbox == "" && pending(complaintPause, s["complaint"].Int64(), 0):
			row.Paused = complaintPause
			row.feedbackID = s["complaint"].Int64()
		// Also honor acknowledgements from before the Amanda threshold change.
		case optReason != "" && pending(optOutPause, optID, auditID) &&
			(optReason == optOutPause || pending(optReason, optID, auditID)):
			row.Paused = optReason
			row.feedbackID, row.auditID = optID, auditID
		case row.Mailbox != "" && 100*failures > 2*sample:
			// Amanda's notice tracks the current window independently of
			// UTC midnight and any past manual acknowledgement.
			if row == amanda {
				row.BounceWarning = fmt.Sprintf("最近 %d 封中有 %d 封硬退信，硬退信率超过 2%%，请核对收件地址。", sample, failures)
			} else if pending(bouncePause, s["latest_hard"].Int64(), 0) {
				row.Paused = bouncePause
				row.feedbackID = s["latest_hard"].Int64()
			}
		}
	}
	failed, err := tx.Ctx(ctx).GetAll(`SELECT DISTINCT f.mailbox FROM okwhip_mail_feedback f
 LEFT JOIN okwhip_mail_resumes r ON r.line=f.line AND r.mailbox=f.mailbox AND r.reason=?
 WHERE f.kind='auth_failed' AND f.line='outreach' AND f.id>COALESCE(r.feedback_id,0)`, authPause)
	if err != nil {
		return Report{}, err
	}
	for _, r := range failed {
		row := get(Outreach, r["mailbox"].String())
		row.Paused, row.feedbackID, row.auditID = authPause, 0, 0
	}
	for _, r := range rows {
		report.Rows = append(report.Rows, *r)
	}
	sort.Slice(report.Rows, func(i, j int) bool {
		a, b := report.Rows[i], report.Rows[j]
		if a.Line != b.Line {
			return a.Line == Resend
		}
		return a.Mailbox < b.Mailbox
	})
	return report, nil
}

func Summary(ctx context.Context, db gdb.DB) (out Report, err error) {
	if db == nil {
		return out, ErrInvalid
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var e error
		out, e = summaryTx(ctx, tx, time.Now())
		return e
	})
	return
}

func (report Report) allowed(line, box string) bool {
	for _, r := range report.Rows {
		if r.Line == line && (r.Mailbox == "" || r.Mailbox == box) && r.Paused != "" {
			return false
		}
	}
	return true
}

// The caller holds the U1 shared gate until the durable attempt commits.
func CheckResend(ctx context.Context, tx gdb.TX, mailbox string) error {
	if err := checkPending(ctx, tx); err != nil {
		return err
	}
	report, err := summaryTx(ctx, tx, time.Now())
	if err != nil {
		return err
	}
	if !report.allowed(Resend, mailbox) {
		return ErrHeld
	}
	return nil
}
