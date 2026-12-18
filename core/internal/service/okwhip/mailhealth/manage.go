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
	Recent    []Receipt `json:"recent"`
	KeyReady  bool      `json:"key_ready"`
	Mailboxes []Box     `json:"mailboxes"`
}

// The browser-only feedback form needs a way to locate a missing receipt.
// Keep these fields out of Report and the separately authorized MCP tool.
type Receipt struct {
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
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var e error
		out.Mailboxes, e = boxes(ctx, tx)
		if e != nil {
			return e
		}
		list, e := tx.Ctx(ctx).GetAll(receipts + `SELECT line,reference,mailbox,email,'accepted' AS state,sent_at FROM sent
 UNION ALL SELECT 'outreach',reference,mailbox,email,state,scheduled_at FROM okwhip_outreach_deliveries
 WHERE state<>'accepted' ORDER BY sent_at DESC,reference DESC LIMIT 20`)
		if e != nil {
			return e
		}
		out.Recent = make([]Receipt, 0, len(list))
		for _, r := range list {
			out.Recent = append(out.Recent, Receipt{r["line"].String(), r["reference"].String(), r["mailbox"].String(), r["email"].String(), r["state"].String(), r["sent_at"].Int64()})
		}
		out.Report, e = summaryTx(ctx, tx, time.Now())
		return e
	})
	return
}

type Mailbox struct {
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
	var sealed string
	if in.Password != "" {
		var err error
		sealed, err = outreachsmtp.Seal(in.Email, in.Password)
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
		if found && in.Active {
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
		rows, err := tx.Ctx(ctx).GetAll(receipts+`SELECT mailbox,email FROM sent WHERE line=? AND reference=? LIMIT 2`, in.Line, in.Reference)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrInvalid
		}
		mailbox, email := rows[0]["mailbox"].String(), rows[0]["email"].String()
		if mailbox == "" {
			return ErrInvalid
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
	})
	return err == nil, err
}

type ResumeInput struct {
	Line    string `json:"line"`
	Mailbox string `json:"mailbox"`
	Reason  string `json:"reason"`
}

// Acknowledge only the displayed condition. Other causes remain blocked.
// Neither recipient suppressions nor event history can be cleared here.
func Resume(ctx context.Context, db gdb.DB, actor int64, in ResumeInput) (bool, error) {
	if db == nil || actor <= 0 || !validLine(in.Line) || in.Reason == "" || in.Reason == authPause {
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
			hasU2, err := u2Installed(ctx, tx)
			if err != nil {
				return err
			}
			var auditID int64
			if hasU2 {
				last, e := tx.Ctx(ctx).GetValue("SELECT COALESCE(MAX(id),0) FROM okwhip_unsubscribe_audit")
				if e != nil {
					return e
				}
				auditID = last.Int64()
			}
			_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_resumes(line,mailbox,reason,actor,stamp,feedback_id,audit_id)
    VALUES(?,?,?,?,?,(SELECT COALESCE(MAX(id),0) FROM okwhip_mail_feedback),?)
    ON CONFLICT(line,mailbox,reason) DO UPDATE SET actor=excluded.actor,stamp=excluded.stamp,feedback_id=excluded.feedback_id,audit_id=excluded.audit_id`,
				in.Line, in.Mailbox, in.Reason, actor, now.Unix(), auditID)
			return err
		}
		return ErrInvalid
	})
	return err == nil, err
}

func CheckOutreach(ctx context.Context, tx gdb.TX, email string) error {
	report, err := summaryTx(ctx, tx, time.Now())
	if err != nil {
		return err
	}
	if !report.allowed(Outreach, email) {
		return ErrHeld
	}
	return nil
}
