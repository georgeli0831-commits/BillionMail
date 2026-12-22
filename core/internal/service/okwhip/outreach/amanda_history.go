package outreach

import (
	"context"
	"strconv"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"github.com/gogf/gf/v2/database/gdb"
)

func (in AmandaThreadsInput) valid() bool {
	if in.History != "" || in.Before != "" {
		n, e := strconv.ParseInt(in.Before, 10, 64)
		return e == nil && n > 0 && strconv.FormatInt(n, 10) == in.Before && threadRef.MatchString(in.History) && in == (AmandaThreadsInput{History: in.History, Before: in.Before})
	}
	switch in.View {
	case "", "waiting", "due", "plans", "all", "feedback":
	default:
		return false
	}
	return in.Page >= 0 && in.Page < 10000000 && in.GroupID >= 0 && validText(in.Query, 0, 120, false)
}

// Filter before paging. Unread, company and date predicates always use the
// owner-scoped envelope, including when a deep link asks for older messages.
func (a amandaSnapshot) loadConversations(ctx context.Context, tx gdb.TX, out *AmandaThreads, in AmandaThreadsInput) error {
	out.Today = a.now.In(officeTime).Format(time.DateOnly)
	tomorrow, _ := time.ParseInLocation(time.DateOnly, out.Today, officeTime)
	order := "(unread>0) DESC,latest DESC,thread_ref"
	args := []any{a.actor, a.status.Sender}
	filter := ""
	if in.History != "" {
		filter += " AND m.thread_ref=?"
		args = append(args, in.History)
	}
	if in.GroupID != 0 {
		filter += ` AND EXISTS(SELECT 1 FROM okwhip_amanda_group_members gm JOIN okwhip_amanda_groups g ON g.id=gm.group_id
 WHERE g.actor=m.actor AND g.id=? AND gm.email_key=root.email)`
		args = append(args, in.GroupID)
	}
	where := "true"
	if in.Query != "" {
		where += " AND (strpos(lower(root.email),lower(?))>0 OR strpos(lower(org.company_name),lower(?))>0)"
		args = append(args, in.Query, in.Query)
	}
	if in.History == "" {
		switch in.View {
		case "":
			where += " AND newest_in IS NOT NULL"
		case "feedback":
			where += ` AND EXISTS(SELECT 1 FROM okwhip_mail_feedback fdb JOIN okwhip_outreach_deliveries src ON src.reference=fdb.reference
 WHERE src.actor=t.actor AND src.mailbox=root.mailbox AND src.email=root.email AND fdb.line='outreach'
 AND (fdb.kind IN ('complaint','unsubscribe') OR EXISTS(SELECT 1 FROM okwhip_amanda_messages sent
 WHERE sent.actor=t.actor AND sent.thread_ref=t.thread_ref AND sent.direction='out' AND sent.delivery_ref=src.reference))
 AND fdb.kind IN ('hard_bounce','soft_bounce','policy_rejection','complaint','unsubscribe'))`
		case "waiting":
			where += " AND newest_in IS NULL"
		case "due", "plans":
			where += " AND f.status='open'"
			if in.View == "due" {
				where += " AND f.due<?"
				args = append(args, tomorrow.AddDate(0, 0, 1).Unix())
			}
			order = "due,latest DESC,thread_ref"
		}
	}
	before, _ := strconv.ParseInt(in.Before, 10, 64)
	args = append(args, in.Page*100, before, before, before)
	rows, err := tx.Ctx(ctx).GetAll(`WITH `+companyLinks+`, totals AS (
 SELECT m.thread_ref,m.actor,max(m.stamp) AS latest,max(m.id) FILTER (WHERE m.direction='in') AS newest_in,
 `+amandaUnreadCount+` AS unread`+amandaInboxScope+filter+` GROUP BY m.thread_ref,m.actor),
 matching AS (
 SELECT t.*,org.company_name,f.due,f.content plan_content,f.status plan_status,f.version plan_version,
 count(*) over() total
 FROM totals t JOIN okwhip_outreach_deliveries root ON root.reference=t.thread_ref AND root.actor=t.actor
 LEFT JOIN links org ON org.email=root.email
 LEFT JOIN okwhip_amanda_followups f ON f.actor=t.actor AND f.thread_ref=t.thread_ref WHERE `+where+`),
 recent AS (SELECT *,row_number() OVER(ORDER BY `+order+`) AS ordinal FROM matching ORDER BY `+order+` LIMIT 100 OFFSET ?),
 checked AS (SELECT r.*,root.mailbox,root.email,coalesce(root.evidence->>'delivery_address',root.email) AS recipient,
 feedback.kind IS NOT NULL AS any_feedback,thread_result.kind,thread_result.stamp feedback_at,thread_result.reason,`+syncPending+` sync_pending,CASE WHEN r.newest_in IS NULL THEN `+eligibleRoot+` ELSE false END AS eligible,
 CASE WHEN r.newest_in IS NULL THEN `+companyReplied+` ELSE false END AS paused
 FROM recent r JOIN okwhip_outreach_deliveries root ON root.reference=r.thread_ref AND root.actor=r.actor
 LEFT JOIN links org ON org.email=root.email `+lastFeedback+threadFeedback+`)
 SELECT m.*,r.unread,r.recipient,r.company_name,r.total,r.newest_in,r.eligible,r.paused,r.sync_pending,r.any_feedback,r.kind,r.feedback_at,r.reason,
 r.due,r.plan_content,r.plan_status,r.plan_version
 FROM checked r
 JOIN LATERAL (SELECT x.*,d.state,count(*) over() available FROM okwhip_amanda_messages x
 JOIN okwhip_outreach_deliveries d ON d.reference=x.delivery_ref AND d.actor=r.actor AND d.mailbox=r.mailbox AND d.email=r.email
 WHERE x.thread_ref=r.thread_ref AND x.actor=r.actor AND (x.direction='out' OR d.state='accepted')
 AND (?=0 OR x.id<?)
 ORDER BY (x.id=r.newest_in AND ?=0) DESC,x.id DESC LIMIT 50) m ON true
 ORDER BY r.ordinal,m.stamp,m.id`, args...)
	if err != nil {
		return err
	}
	var t *AmandaThread
	for _, r := range rows {
		key := r["thread_ref"].String()
		if t == nil || t.ID != key {
			out.Total = r["total"].Int()
			out.Threads = append(out.Threads, AmandaThread{ID: key, Recipient: r["recipient"].String(), Company: r["company_name"].String(), BlockReason: a.status.BlockReason, Unread: r["unread"].Int(),
				HasMore: r["available"].Int() > 50, Feedback: r["kind"].String(), BounceReason: r["reason"].String(), FeedbackAt: r["feedback_at"].Int64()})
			t = &out.Threads[len(out.Threads)-1]
			if before == 0 {
				if err = a.applyPlan(ctx, tx, t, r); err != nil {
					return err
				}
			}
		}
		l, err := readLetter(r)
		if err != nil {
			return err
		}
		id := r["id"].Int64()
		item := AmandaMessage{ID: strconv.FormatInt(id, 10), Direction: r["direction"].String(), At: r["stamp"].Int64(), Body: l.Body, State: r["state"].String()}
		if item.Direction == "in" {
			item.State = "received"
			t.Subject = replySubject(l.Subject)
		} else if t.Subject == "" {
			t.Subject = replySubject(l.Subject)
		}
		// A late-arriving inbound pinned into a full page must not skip the gap.
		cursor, _ := strconv.ParseInt(t.Before, 10, 64)
		if (before != 0 || id != r["newest_in"].Int64()) && (cursor == 0 || id < cursor) {
			t.Before = item.ID
		}
		t.UpdatedAt = item.At
		t.Messages = append(t.Messages, item)
	}
	for i := range out.Threads {
		t := &out.Threads[i]
		if t.Messages[len(t.Messages)-1].Direction == "in" {
			t.DraftState = "disabled"
		}
		if !t.HasMore {
			t.Before = ""
		}
	}
	return nil
}

func (a amandaSnapshot) applyPlan(ctx context.Context, tx gdb.TX, t *AmandaThread, r gdb.Record) error {
	inbound := r["newest_in"].Int64() > 0
	if v := r["plan_version"].Int64(); v > 0 {
		due := r["due"].Int64()
		l, err := planKey(a.actor, t.ID, v, due).open(r["plan_content"].String())
		if err != nil {
			return err
		}
		t.Followup = &AmandaPlan{Version: v, Request: l.Subject, Note: l.Body, Date: time.Unix(due, 0).In(officeTime).Format(time.DateOnly), Status: r["plan_status"].String()}
	}
	var pause string
	switch {
	case inbound:
		pause = "客户已回信，请处理来信。"
	case r["sync_pending"].Bool():
		pause = "正在核对收件进度和退订记录，请在同步完成后刷新。"
	case r["paused"].Bool():
		pause = "同一客户或同公司已有新回复，请先处理来信。"
	case t.Feedback != "" || r["any_feedback"].Bool():
		pause = "已有退信或拒收反馈，请先核实。"
	case !r["eligible"].Bool():
		pause = "仅限已审核、已受理且尚未补件的原信。"
	}
	if inbound || pause == "" {
		if err := bulkmail.CheckAmandaReplyTx(ctx, tx, t.Recipient); err != nil {
			t.BlockReason = "该地址已退订、禁联或存在未核实的记录，无法直接回复。"
			pause = t.BlockReason
		} else if inbound {
			t.CanReply = a.status.Enabled
		}
	}
	if !inbound && pause != "" && t.BlockReason == "" {
		t.BlockReason = pause
	}
	t.Eligible = pause == ""
	if p := t.Followup; p != nil && p.Status == "open" {
		p.Paused = pause
		if !inbound && pause == "" {
			if r["due"].Int64() <= a.now.Unix() {
				t.CanReply = a.status.Enabled
			} else {
				t.BlockReason = "尚未到补件日期。"
			}
		} else if !inbound {
			t.BlockReason = pause
		}
	}
	return nil
}
