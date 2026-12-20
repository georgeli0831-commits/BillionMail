package outreach

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"github.com/gogf/gf/v2/database/gdb"
)

// The owner promises a specific item. This is neither a queue nor a dispatch authorization.
type AmandaFollowupInput struct {
	ThreadID string `json:"thread_id"`
	Version  int64  `json:"version"`
	Action   string `json:"action"`
	Request  string `json:"request"`
	Note     string `json:"note"`
	Date     string `json:"date"`
}
type AmandaPlan struct {
	Version int64  `json:"version"`
	Request string `json:"request"`
	Note    string `json:"note"`
	Date    string `json:"date"`
	Status  string `json:"status"`
	Paused  string `json:"paused,omitempty"`
}

var errPlan = errors.New("请刷新会话并核对补件日期、原始请求、客户回复和拒收记录")
var officeTime = time.FixedZone("UTC+8", 8*3600)

// Resolve only explicit, unambiguous CRM links. An email provider or suffix
// is never a company identifier. Ignore archived companies and contacts.
var companyLinks = `links AS (
 SELECT lower(btrim(c.email)) email,min(c.company_id) company_id,min(co.name) company_name
 FROM okwhip_sourcing_contacts c JOIN okwhip_sourcing_companies co ON co.id=c.company_id
 WHERE btrim(c.email)<>'' AND ` + auditarchive.Clause(true, auditarchive.CompanyContact, "c.id") + ` AND ` + auditarchive.Clause(true, auditarchive.Company, "co.id") + `
 GROUP BY lower(btrim(c.email)) HAVING count(distinct c.company_id)=1)`

// Only an accepted, manually approved original Amanda batch can be supplemented.
// In particular a test, an automatic response or a supplement cannot seed another one.
const eligibleRoot = `(root.evidence->>'amanda_review_id' IS NOT NULL AND root.evidence->>'step'='1'
 AND root.evidence->>'batch_reviewed'='true' AND root.evidence->>'confirmed'='true'
 AND NOT EXISTS(SELECT 1 FROM okwhip_amanda_messages follow WHERE follow.thread_ref=root.reference
 AND follow.actor=root.actor AND (follow.direction='in' OR follow.delivery_ref<>root.reference))
 AND EXISTS(SELECT 1 FROM okwhip_amanda_messages src WHERE src.thread_ref=root.reference
 AND src.actor=root.actor AND src.direction='out' AND src.delivery_ref=root.reference))`

// Use reception order, never the untrusted Date header. A human reply from
// another contact at the same linked company pauses parallel commitments.
const companyReplied = `EXISTS(SELECT 1 FROM okwhip_amanda_messages incoming
 JOIN okwhip_outreach_deliveries peer ON peer.reference=incoming.delivery_ref AND peer.actor=incoming.actor
 LEFT JOIN links p ON p.email=peer.email
 WHERE incoming.actor=root.actor AND incoming.direction='in' AND peer.mailbox=root.mailbox AND peer.state='accepted'
 AND (peer.email=root.email OR p.company_id=org.company_id)
 AND incoming.id>(SELECT min(src.id) FROM okwhip_amanda_messages src WHERE src.actor=root.actor
 AND src.thread_ref=root.reference AND src.direction='out'))`

const lastFeedback = ` LEFT JOIN LATERAL (SELECT f.kind,f.stamp FROM okwhip_outreach_deliveries fx
 JOIN okwhip_mail_feedback f ON f.reference=fx.reference AND f.line='outreach'
 WHERE fx.actor=root.actor AND fx.email=root.email AND fx.mailbox=root.mailbox
 AND f.kind IN ('hard_bounce','soft_bounce','policy_rejection','complaint','unsubscribe')
 ORDER BY f.stamp DESC,f.id DESC LIMIT 1) feedback ON true `

func planKey(owner int64, thread string, version, due int64) messageKey {
	return messageKey{Actor: owner, Thread: thread, Ref: thread, Direction: "reminder", Event: strconv.FormatInt(version, 10), Stamp: due}
}
func AmandaFollowup(ctx context.Context, db gdb.DB, actor int64, in AmandaFollowupInput) (bool, error) {
	return liveAmanda().plan(ctx, db, actor, in)
}
func (s amandaService) plan(ctx context.Context, db gdb.DB, actor int64, in AmandaFollowupInput) (bool, error) {
	if !threadRef.MatchString(in.ThreadID) || in.Version < 0 || in.Version >= 1<<53-1 {
		return false, errPlan
	}
	due, err := time.ParseInLocation(time.DateOnly, in.Date, officeTime)
	switch in.Action {
	case "save":
		if err != nil || !validText(in.Request, 1, 500, true) || !validText(in.Note, 1, 500, true) || strings.TrimSpace(in.Request) == "" || strings.TrimSpace(in.Note) == "" {
			return false, errPlan
		}
	case "close":
		if in.Version == 0 || in.Date != "" || in.Request != "" || in.Note != "" {
			return false, errPlan
		}
	default:
		return false, errPlan
	}
	err = s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if in.Action == "close" {
			row, err := tx.Ctx(ctx).GetOne(`UPDATE okwhip_amanda_followups SET status='closed' WHERE actor=? AND thread_ref=? AND version=? AND status='open' RETURNING version`, actor, in.ThreadID, in.Version)
			if err != nil {
				return err
			}
			if row.IsEmpty() {
				return errPlan
			}
			return invalidatePlans(ctx, tx, actor)
		}
		if due.AddDate(0, 0, 1).Unix() <= a.now.Unix() || due.After(a.now.AddDate(2, 0, 0)) {
			return errPlan
		}
		root, err := a.supplementRoot(ctx, tx, in.ThreadID)
		if err != nil {
			return err
		}
		if root["plan_status"].String() == "submitted" || root["plan_version"].Int64() != in.Version {
			return errPlan
		}
		if err = bulkmail.CheckAmandaReplyTx(ctx, tx, root["email"].String()); err != nil {
			return errPlan
		}
		sealed, err := planKey(actor, in.ThreadID, in.Version+1, due.Unix()).seal(letter{Subject: in.Request, Body: in.Note})
		if err != nil {
			return err
		}
		row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_followups(actor,thread_ref,version,due,content,status)
 VALUES(?,?,?,?,?,'open') ON CONFLICT(actor,thread_ref) DO UPDATE SET status='open',version=excluded.version,due=excluded.due,content=excluded.content
 WHERE okwhip_amanda_followups.version=? AND okwhip_amanda_followups.status<>'submitted' RETURNING version`, actor, in.ThreadID, in.Version+1, due.Unix(), sealed, in.Version)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return errPlan
		}
		return invalidatePlans(ctx, tx, actor)
	})
	return err == nil, safe(err)
}

const syncPending = `EXISTS(SELECT 1 FROM okwhip_amanda_inbox i WHERE i.actor=root.actor AND
 (i.sync_error OR i.backlog OR i.optout_before>0))`

func (a amandaSnapshot) supplementRoot(ctx context.Context, tx gdb.TX, thread string) (gdb.Record, error) {
	row, err := tx.Ctx(ctx).GetOne(`WITH `+companyLinks+`
 SELECT m.*,root.email,coalesce(root.evidence->>'delivery_address',root.email) recipient,m.id AS version,
 f.version plan_version,f.status plan_status,f.due,f.content plan_content,org.company_id
 FROM okwhip_outreach_deliveries root JOIN okwhip_amanda_messages m ON m.actor=root.actor
 AND m.thread_ref=root.reference AND m.delivery_ref=root.reference AND m.direction='out'
 LEFT JOIN okwhip_amanda_followups f ON f.actor=root.actor AND f.thread_ref=root.reference
 LEFT JOIN links org ON org.email=root.email `+lastFeedback+`
 WHERE root.actor=? AND root.mailbox=? AND root.reference=? AND root.state='accepted'
 AND `+eligibleRoot+` AND NOT `+companyReplied+` AND feedback.kind IS NULL AND NOT `+syncPending, a.actor, a.status.Sender, thread)
	if err != nil {
		return nil, err
	}
	if row.IsEmpty() {
		return nil, errPlan
	}
	return row, nil
}

// The inbox badge poll also invalidates a plan edited on a different device.
// Do not insert a sync row here: only IMAP initialization owns its cursors.
func invalidatePlans(ctx context.Context, tx gdb.TX, actor int64) error {
	_, err := tx.Ctx(ctx).Exec("UPDATE okwhip_amanda_inbox SET draft_revision=draft_revision+1 WHERE actor=?", actor)
	return err
}
