package mailhealth

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

type Status struct {
	Report
	AliMailEnabled bool      `json:"alimail_enabled"`
	Recent         []Receipt `json:"recent"`
	Pending        []Receipt `json:"pending"`
	KeyReady       bool      `json:"key_ready"`
	Mailboxes      []Box     `json:"mailboxes"`
}

// The browser-only feedback form needs a way to locate a missing receipt.
// Keep these fields out of Report and the separately authorized MCP tool.
type Receipt struct {
	RepliedAt int64  `json:"replied_at"`
	Line      string `json:"line"`
	Reference string `json:"reference"`
	Mailbox   string `json:"mailbox"`
	Recipient string `json:"recipient"`
	State     string `json:"state"`
	SentAt    int64  `json:"sent_at"`
}

func Inspect(ctx context.Context, db gdb.DB, actor int64, _ struct{}) (out Status, err error) {
	if actor <= 0 || db == nil {
		return out, ErrInvalid
	}
	out.KeyReady = outreachsmtp.KeyReady()
	out.AliMailEnabled = mailboxEnabled()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var e error
		out.Mailboxes, e = boxes(ctx, tx)
		if e != nil {
			return e
		}
		list, e := tx.Ctx(ctx).GetAll(receipts + `, recent AS (
 SELECT line,reference,mailbox,email,'accepted' AS state,sent_at FROM sent
 UNION ALL SELECT 'outreach',reference,mailbox,email,state,scheduled_at FROM okwhip_outreach_deliveries
 WHERE state<>'accepted' ORDER BY sent_at DESC,reference DESC LIMIT 20)
 SELECT r.*,COALESCE(f.stamp,0) AS replied_at FROM recent r LEFT JOIN okwhip_mail_feedback f
 ON f.line=r.line AND f.reference=r.reference AND f.mailbox=r.mailbox AND f.kind='reply'
 ORDER BY r.sent_at DESC,r.reference DESC`)
		if e != nil {
			return e
		}
		out.Recent = make([]Receipt, 0, len(list))
		for _, r := range list {
			out.Recent = append(out.Recent, Receipt{r["replied_at"].Int64(), r["line"].String(), r["reference"].String(), r["mailbox"].String(), r["email"].String(), r["state"].String(), r["sent_at"].Int64()})
		}
		out.Pending, e = pendingReviews(ctx, tx, time.Now())
		if e != nil {
			return e
		}
		out.Report, e = summaryTx(ctx, tx, time.Now())
		for i := range out.Rows {
			out.Rows[i].PauseVersion = out.Rows[i].version()
		}
		return e
	})
	return
}

type Mailbox struct {
	Provider string `json:"provider"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Limits   []int  `json:"limits"`
	Active   bool   `json:"active"`
	Password string `json:"password"`
}

func Save(ctx context.Context, db gdb.DB, actor int64, in Mailbox) (bool, error) {
	if actor <= 0 || db == nil || outreachsmtp.ValidateIdentity(in.Email, in.Name) != nil || outreachpolicy.ValidateLimits(in.Limits) != nil {
		return false, ErrInvalid
	}
	// Older clients omit provider. They can only operate on Workspace credentials.
	if in.Provider == "" {
		in.Provider = outreachsmtp.ProviderGmail
	}
	if in.Provider != outreachsmtp.ProviderGmail && in.Provider != outreachsmtp.ProviderAliyun || in.Provider == outreachsmtp.ProviderAliyun && in.Active {
		return false, ErrInvalid
	}
	var sealed string
	if in.Password != "" {
		var err error
		sealed, err = outreachsmtp.SealFor(in.Provider, in.Email, in.Password)
		if err != nil {
			return false, ErrInvalid
		}
	}
	limits, _ := json.Marshal(in.Limits)
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		list, err := tx.Ctx(ctx).GetAll("SELECT email,credential,active,activated FROM okwhip_outreach_mailboxes FOR UPDATE")
		if err != nil {
			return err
		}
		var activated int64
		found := false
		for _, r := range list {
			if r["email"].String() == in.Email {
				if outreachsmtp.ProviderOf(r["credential"].String()) != in.Provider {
					return ErrInvalid
				}
				found = true
				if sealed == "" {
					sealed = r["credential"].String()
				}
				if in.Active && r["active"].Bool() {
					activated = r["activated"].Int64()
				}
			}
		}
		if (!found && len(list) >= 2) || sealed == "" || (in.Active && outreachsmtp.CheckCredential(in.Email, sealed) != nil) {
			return ErrInvalid
		}
		if in.Active && activated == 0 {
			activated = time.Now().Unix()
		}
		if found && (in.Active || in.Provider == outreachsmtp.ProviderAliyun && in.Password != "") {
			failed, err := tx.Ctx(ctx).GetValue(`SELECT MAX(f.id) FROM okwhip_mail_feedback f
 LEFT JOIN okwhip_mail_resumes r ON r.line=f.line AND r.mailbox=f.mailbox AND r.reason=?
 WHERE f.kind='auth_failed' AND f.line='outreach' AND f.mailbox=? AND f.id>COALESCE(r.feedback_id,0)`, authPause, in.Email)
			if err != nil {
				return err
			}
			if failed.Int64() > 0 {
				if in.Password == "" {
					return ErrInvalid
				}
				_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_resumes(line,mailbox,reason,actor,stamp,feedback_id,audit_id)
 VALUES('outreach',?,?,?,?,?,0) ON CONFLICT(line,mailbox,reason) DO UPDATE SET actor=excluded.actor,stamp=excluded.stamp,feedback_id=excluded.feedback_id`,
					in.Email, authPause, actor, time.Now().Unix(), failed.Int64())
				if err != nil {
					return err
				}
			}
		}
		_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_outreach_mailboxes(email,name,credential,limits,active,activated,updated_by)
   VALUES(?,?,?,CAST(? AS jsonb),?,?,?) ON CONFLICT(email) DO UPDATE SET name=excluded.name,credential=excluded.credential,
   limits=excluded.limits,active=excluded.active,activated=excluded.activated,updated_by=excluded.updated_by`,
			in.Email, in.Name, sealed, string(limits), in.Active, activated, actor)
		return err
	})
	return err == nil, err
}

type Event struct {
	Line      string `json:"line"`
	Reference string `json:"reference"`
	Kind      string `json:"kind"`
	Note      string `json:"note"`
}

func validLine(line string) bool { return line == Resend || line == Outreach }

// Actor zero is reserved for a verified callback. Derive the recipient only
// from a unique receipt. Never trust a posted address or persist reply text.
func Record(ctx context.Context, db gdb.DB, actor int64, in Event) (bool, error) {
	if !validLine(in.Line) || db == nil || actor < 0 || len(in.Note) > 4096 || len(in.Reference) > 200 || strings.TrimSpace(in.Reference) == "" {
		return false, ErrInvalid
	}
	review := strings.HasPrefix(in.Kind, "reviewed_")
	if review {
		if actor <= 0 || in.Line != Resend || in.Note != "" {
			return false, ErrInvalid
		}
		in.Kind = strings.TrimPrefix(in.Kind, "reviewed_")
	}
	switch in.Kind {
	case "reply", "hard_bounce", "soft_bounce", "complaint", "unsubscribe":
	default:
		return false, ErrInvalid
	}
	kinds := []string{in.Kind}
	if in.Kind == "reply" {
		note := strings.ToLower(in.Note)
		if strings.Contains(note, "spam") || strings.Contains(note, "abuse") {
			kinds = append(kinds, "complaint")
		}
		if strings.Contains(note, "unsubscribe") {
			kinds = append(kinds, "unsubscribe")
		}
	}
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		return recordLocked(ctx, tx, actor, in, kinds, review)
	})
	return err == nil, err
}

type ResumeInput struct {
	Line         string `json:"line"`
	Mailbox      string `json:"mailbox"`
	Reason       string `json:"reason"`
	PauseVersion string `json:"pause_version"`
}

// Acknowledge only the displayed condition. Other causes remain blocked.
// Neither recipient suppressions nor event history can be cleared here.
func Resume(ctx context.Context, db gdb.DB, actor int64, in ResumeInput) (bool, error) {
	if db == nil || actor <= 0 || !validLine(in.Line) || in.Reason == "" || in.Reason == authPause || in.PauseVersion == "" {
		return false, ErrInvalid
	}
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		now := time.Now()
		report, err := summaryTx(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, r := range report.Rows {
			if r.Line != in.Line || r.Mailbox != in.Mailbox || r.Paused != in.Reason {
				continue
			}
			if r.version() != in.PauseVersion {
				return ErrInvalid
			}
			_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_resumes(line,mailbox,reason,actor,stamp,feedback_id,audit_id)
    VALUES(?,?,?,?,?,?,?)
    ON CONFLICT(line,mailbox,reason) DO UPDATE SET actor=excluded.actor,stamp=excluded.stamp,feedback_id=excluded.feedback_id,audit_id=excluded.audit_id`,
				in.Line, in.Mailbox, in.Reason, actor, now.Unix(), r.feedbackID, r.auditID)
			return err
		}
		return ErrInvalid
	})
	return err == nil, err
}

func CheckOutreach(ctx context.Context, tx gdb.TX, email string) error {
	if err := checkPending(ctx, tx); err != nil {
		return err
	}
	report, err := summaryTx(ctx, tx, time.Now())
	if err != nil {
		return err
	}
	if !report.allowed(Outreach, email) {
		return ErrHeld
	}
	return nil
}

func recordLocked(ctx context.Context, tx gdb.TX, actor int64, in Event, kinds []string, review bool) error {
	if review {
		row, e := tx.Ctx(ctx).GetOne(receipts+`UPDATE okwhip_unmatched_resend_events p SET reviewed_at=?,reviewed_by=?
 WHERE reference=? AND kind=? AND NOT matched AND (reviewed_at=0 OR `+lateReceipt+`) RETURNING reference`, time.Now().Unix(), actor, in.Reference, in.Kind)
		if e != nil {
			return e
		}
		if row.IsEmpty() {
			return ErrInvalid
		}
	}
	rows, err := tx.Ctx(ctx).GetAll(receipts+`SELECT mailbox,email FROM sent WHERE line=? AND reference=? LIMIT 2`, in.Line, in.Reference)
	if err != nil {
		return err
	}
	if len(rows) == 0 && review {
		return nil
	}
	if len(rows) == 0 && actor == 0 && in.Line == Resend {
		// Signed team-wide events can refer to transactional mail. Store
		// only the provider ID and kind, never the posted address or body.
		_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_unmatched_resend_events(reference,kind,received_at)
 VALUES(?,?,?) ON CONFLICT DO NOTHING`, in.Reference, in.Kind, time.Now().Unix())
		return err
	}
	if len(rows) != 1 {
		return ErrInvalid
	}
	mailbox, email := rows[0]["mailbox"].String(), rows[0]["email"].String()
	if mailbox == "" {
		return ErrInvalid
	}
	if in.Line == Resend && (actor == 0 || review) {
		_, err = tx.Ctx(ctx).Exec("UPDATE okwhip_unmatched_resend_events SET matched=true WHERE reference=? AND kind=?", in.Reference, in.Kind)
		if err != nil {
			return err
		}
	}
	for _, kind := range kinds {
		row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
    VALUES (?,?,?,?,?,?) ON CONFLICT DO NOTHING RETURNING id`, in.Line, in.Reference, kind, mailbox, time.Now().Unix(), actor)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			continue
		}
		if kind == "unsubscribe" || kind == "complaint" {
			// Removing a later suppression must never revive prior consent,
			// even when the address had already been suppressed.
			stamp := time.Now().Unix()
			if _, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_mail_consent_events
 (email,state,source,reference,occurred_at,recorded_at,recorded_by)
 VALUES (?,'revoked','system_unsubscribe',?,?,?,0) ON CONFLICT DO NOTHING`,
				email, "feedback:"+row["id"].String(), stamp, stamp); err != nil {
				return err
			}
		}
		if kind == "complaint" || kind == "hard_bounce" || kind == "unsubscribe" {
			if _, _, err = suppression.ApplyPublicOptOutTx(ctx, tx, email, "mail_"+kind, "system"); err != nil {
				return err
			}
		}
	}
	return nil
}
