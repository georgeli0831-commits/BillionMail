package outreach

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestAmandaFollowupAndHistoryPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const owner int64 = 7
	ctx := context.Background()
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var got []outreachsmtp.Message
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error { got = append(got, m); return nil }}
	ref := func(i int) string { return fmt.Sprintf("ws-%032x", i) }
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 SELECT 'ws-'||lpad(to_hex(i),32,'0'),'buyer'||i||'@vendor.invalid','vendor.invalid',?,?,?,'accepted',?,
 '{"step":1,"amanda_review_id":1,"confirmed":true,"batch_reviewed":true}',7 FROM generate_series(1,101) i`, outreachsmtp.AmandaEmail, now.Unix()-86400, now.Unix()-86400, now.Unix()-86400)
	exec(`INSERT INTO okwhip_sourcing_companies VALUES (1,'Example Kitchen','vendor.invalid','candidate'),(2,'Other Kitchen','vendor.invalid','candidate')`)
	exec(`INSERT INTO okwhip_sourcing_contacts VALUES(1,1,'buyer1@vendor.invalid'),(2,1,'buyer2@vendor.invalid'),(3,2,'buyer3@vendor.invalid')`)
	insert := func(start, end int, dir string) {
		t.Helper()
		err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			for i := start; i <= end; i++ {
				root := ref(i)
				if i > 101 {
					root = ref(1)
				}
				key := messageKey{owner, root, root, dir, fmt.Sprintf("%s:%d", dir, i), now.Unix() - 1000 + int64(i)}
				if _, err := (key).insert(ctx, tx, letter{Subject: "Catalog", Body: "Private test", MessageID: "<fixture@vendor.invalid>"}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	insert(1, 101, "out")
	list := func(input AmandaThreadsInput) AmandaThreads {
		t.Helper()
		out, err := s.conversations(ctx, db, owner, input, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if list(AmandaThreadsInput{}).Total != 0 {
		t.Fatal("empty inbox contains outbound")
	}
	if page := list(AmandaThreadsInput{View: "waiting", Page: 1}); page.Total != 101 || len(page.Threads) != 1 || page.Threads[0].ID != ref(1) {
		t.Fatal("missing page two")
	}
	lookup := AmandaThreadsInput{View: "waiting", Query: "example KIT"}
	if list(lookup).Total != 2 {
		t.Fatal("company lookup crossed unlinked contacts")
	}
	task := AmandaFollowupInput{ThreadID: ref(1), Action: "save", Date: "2030-01-08", Request: "Private request for a catalog", Note: "Private notes"}
	if _, err := s.plan(ctx, db, owner+1, task); err == nil {
		t.Fatal("not owner")
	}
	for i := 1; i <= 3; i++ {
		task.ThreadID = ref(i)
		if ok, err := s.plan(ctx, db, owner, task); !ok || err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.plan(ctx, db, owner, task); err == nil {
		t.Fatal("stale version")
	}
	count("okwhip_amanda_followups WHERE content LIKE '%Private%'", 0)
	due := AmandaThreadsInput{View: "due"}
	if list(due).Total != 0 || list(AmandaThreadsInput{View: "plans"}).Total != 3 {
		t.Fatal("early due")
	}
	msg := AmandaReplyInput{ThreadID: ref(1), Body: "Your requested information.", FollowupVersion: 1}
	if _, _, err := s.reply(ctx, db, owner, msg, ""); err == nil {
		t.Fatal("premature supplement")
	}
	now = now.Add(4 * time.Hour)
	if next := list(due); next.Total != 3 || len(got) != 0 || !next.Threads[0].CanReply || next.Threads[0].Followup.Request != task.Request {
		t.Fatalf("bad reminder total=%d left=%d threads=%+v", next.Total, next.Remaining, next.Threads)
	}
	p, _, err := s.reply(ctx, db, owner, msg, "")
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO okwhip_amanda_inbox(actor,backlog,optout_before) VALUES(7,true,0)")
	if _, _, err = s.reply(ctx, db, owner, msg, p.Fingerprint); err == nil || len(got) > 0 {
		t.Fatal("supplement escaped during backlog")
	}
	exec("UPDATE okwhip_amanda_inbox SET backlog=false")
	for _, q := range mailhealth.SchemaStatements() {
		exec(q)
	}
	count("okwhip_amanda_followups WHERE status='open'", 3)
	count("okwhip_amanda_inbox WHERE actor=7 AND optout_before=0", 1)
	insert(2, 2, "in")
	if _, _, err = s.reply(ctx, db, owner, msg, p.Fingerprint); err == nil || len(got) > 0 {
		t.Fatal("same-company reply did not pause")
	}
	if res := list(lookup); res.Total != 1 || res.Threads[0].Followup.Paused == "" || res.Threads[0].CanReply {
		t.Fatal("paused status")
	}
	msg.ThreadID = ref(3)
	p, _, err = s.reply(ctx, db, owner, msg, "")
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('email','buyer3@vendor.invalid','optout','test',1,1,'fixture')")
	if _, _, err = s.reply(ctx, db, owner, msg, p.Fingerprint); err == nil || len(got) > 0 {
		t.Fatal("optout after preview")
	}
	task.ThreadID = ref(4)
	if _, err = s.plan(ctx, db, owner, task); err != nil {
		t.Fatal(err)
	}
	msg.ThreadID = ref(4)
	p, _, err = s.reply(ctx, db, owner, msg, "")
	if err != nil {
		t.Fatal(err)
	}
	task.Version = 1
	task.Note = "Edited"
	if _, err = s.plan(ctx, db, owner, task); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.reply(ctx, db, owner, msg, p.Fingerprint); err == nil {
		t.Fatal("old review survived an edit")
	}
	msg.FollowupVersion = 2
	p, _, err = s.reply(ctx, db, owner, msg, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, r, err := s.reply(ctx, db, owner, msg, p.Fingerprint); err != nil || r.State != "accepted" || len(got) != 1 || got[0].To != "buyer4@vendor.invalid" || got[0].InReplyTo != "<"+ref(4)+"@"+outreachsmtp.Domain+">" || got[0].References != got[0].InReplyTo {
		t.Fatalf("bad supplement: %v", err)
	}
	if _, _, err = s.reply(ctx, db, owner, msg, p.Fingerprint); err == nil || len(got) != 1 {
		t.Fatal("replayed supplement")
	}
	count("okwhip_amanda_followups WHERE status='submitted'", 1)
	exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach',?,'policy_rejection',?,?,7)", ref(5), outreachsmtp.AmandaEmail, now.Unix())
	flagged := list(AmandaThreadsInput{View: "feedback"})
	if flagged.Total != 1 || flagged.Threads[0].Feedback != "policy_rejection" || flagged.Threads[0].Eligible {
		t.Fatal("feedback not separated from ordinary threads")
	}
	insert(102, 155, "in")
	first := list(AmandaThreadsInput{Query: "buyer1@"}).Threads[0]
	if !first.HasMore || len(first.Messages) != 50 {
		t.Fatal("page length")
	}
	older := list(AmandaThreadsInput{History: first.ID, Before: first.Before})
	if len(older.Threads) != 1 || len(older.Threads[0].Messages) != 5 || older.Threads[0].HasMore {
		t.Fatal("incomplete history")
	}
	if _, err := s.plan(ctx, db, owner, AmandaFollowupInput{ThreadID: ref(1), Action: "close", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if list(due).Total != 2 {
		t.Fatal("closed task still visible")
	}
}
