package outreach

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestAmandaInboxCursor(t *testing.T) {
	const thread = "ws-00000000000000000000000000000001"
	if id, ok := (AmandaInboxInput{Action: "status"}).cursor(); !ok || id != 0 {
		t.Fatal("status must not set a cursor")
	}
	if id, ok := (AmandaInboxInput{"read", thread, "9007199254740993"}).cursor(); !ok || id != 9007199254740993 {
		t.Fatal("lost message ID precision")
	}
	for _, in := range []AmandaInboxInput{{}, {"status", thread, ""}, {"status", "", "1"}, {"read_all", thread, "1"}, {"read", "invalid", "1"}} {
		if _, ok := in.cursor(); ok {
			t.Fatal("invalid action or thread accepted")
		}
	}
	for _, value := range []string{"", "0", "-1", "1.0", "+1", " 1", "01", "1\n", "9223372036854775808"} {
		if _, ok := (AmandaInboxInput{"read", thread, value}).cursor(); ok {
			t.Fatalf("invalid cursor %q", value)
		}
	}
}

func TestAmandaInboxPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const actor int64 = 7
	const first = "ws-00000000000000000000000000000001"
	const other = "ws-00000000000000000000000000000002"
	now := time.Now().UTC()
	s := amandaService{now: func() time.Time { return now }}

	status := func(want int) AmandaInboxStatus {
		t.Helper()
		st, err := AmandaInbox(ctx, db, actor, AmandaInboxInput{Action: "status"})
		if err != nil || st.Unread != want || len(st.Revision) != 64 {
			t.Fatalf("status: want %d unread, got %+v (%v)", want, st, err)
		}
		return st
	}
	base := status(0)
	if base.LastSync != 0 || base.SyncError {
		t.Fatal("new inbox has a phantom sync")
	}
	if _, err := AmandaInbox(ctx, db, actor+1, AmandaInboxInput{Action: "status"}); err == nil {
		t.Fatal("another actor read the badge")
	}
	for _, ref := range []string{first, other} {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES(?,'buyer@vendor.invalid','vendor.invalid',?,?,?,'accepted',?,'{}',7)`, ref, outreachsmtp.AmandaEmail, now.Unix(), now.Unix(), now.Unix())
	}
	incoming := []outreachsmtp.AmandaInbound{
		{Reference: first, Sender: "buyer@vendor.invalid", MessageID: "<a@vendor.invalid>", Subject: "First", Body: "Question one", ReceivedAt: now.Unix() - 3},
		{Reference: first, Sender: "buyer@vendor.invalid", MessageID: "<b@vendor.invalid>", Subject: "Second", Body: "Question two", ReceivedAt: now.Unix() - 1},
		{Reference: other, Sender: "buyer@vendor.invalid", MessageID: "<c@vendor.invalid>", Subject: "Other", Body: "Unrelated", ReceivedAt: now.Unix() - 2},
	}
	scan := func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		for _, v := range incoming {
			if addr, err := lookup(v.Reference); err != nil || addr != v.Sender {
				t.Fatal("missing accepted envelope")
			}
		}
		return syntheticReplies(c, incoming), nil
	}
	scanned, err := s.syncInbox(ctx, db, actor, scan)
	if err != nil || scanned.Synced != 3 || len(scanned.Threads) != 0 {
		t.Fatalf("scan should only import: %v", err)
	}
	synced := status(3)
	if synced.Revision == base.Revision || synced.LastSync != now.Unix() || synced.SyncError {
		t.Fatal("wrong post-sync status")
	}
	exec("UPDATE okwhip_amanda_inbox SET next_sync=500 WHERE actor=7")
	now = now.Add(time.Minute)
	list, err := s.conversations(ctx, db, actor, AmandaThreadsInput{Sync: true}, scan)
	if err != nil || list.Synced != 0 || list.Scanned != 3 || len(list.Threads) != 2 || list.Threads[0].ID != first || list.Threads[0].Unread != 2 || list.Threads[1].Unread != 1 {
		t.Fatalf("duplicate manual sync changed threads: %v", err)
	}
	a, b, c := list.Threads[0].Messages[0].ID, list.Threads[0].Messages[1].ID, list.Threads[1].Messages[0].ID
	if st := status(3); st.Revision != synced.Revision || st.LastSync != now.Unix() {
		t.Fatal("poll caused a phantom thread revision")
	}
	for _, bad := range []AmandaInboxInput{{"read", first, c}, {"read", other, b}, {"read", other, "999999"}} {
		if _, err := AmandaInbox(ctx, db, actor, bad); err == nil {
			t.Fatal("unrelated marker accepted")
		}
	}
	if _, err := AmandaInbox(ctx, db, actor+1, AmandaInboxInput{"read", first, a}); err == nil {
		t.Fatal("foreign actor set a marker")
	}
	count("okwhip_amanda_reads", 0)
	mark := func(thread, id string, want int) AmandaInboxStatus {
		t.Helper()
		st, err := AmandaInbox(ctx, db, actor, AmandaInboxInput{"read", thread, id})
		if err != nil || st.Unread != want {
			t.Fatalf("marker should leave %d unread: %+v %v", want, st, err)
		}
		return st
	}
	if mark(first, a, 2).Revision == synced.Revision {
		t.Fatal("marker did not refresh threads")
	}
	read := mark(first, b, 1)
	if read.Revision != mark(first, a, 1).Revision || read.Revision != mark(first, b, 1).Revision {
		t.Fatal("stale or repeated marker changed revision")
	}
	count("okwhip_amanda_reads", 1)
	list, err = s.conversations(ctx, db, actor, AmandaThreadsInput{}, nil)
	if err != nil || len(list.Threads) != 2 || list.Threads[0].ID != other || list.Threads[1].Unread != 0 {
		t.Fatal("read thread displaced unread")
	}
	beforeDraft := mark(other, c, 0)
	exec("UPDATE okwhip_amanda_inbox SET draft_revision=1 WHERE actor=7")
	draft := status(0)
	if draft.Revision == beforeDraft.Revision {
		t.Fatal("draft refresh lost")
	}
	incoming[0].MessageID = "<late@vendor.invalid>"
	if _, err = s.syncInbox(ctx, db, actor, func(context.Context, string, outreachsmtp.AmandaCursor, outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		return syntheticReplies(outreachsmtp.AmandaCursor{}, incoming), ErrUnavailable
	}); err == nil {
		t.Fatal("partial scan succeeded")
	}
	if st := status(0); !st.SyncError || st.LastSync != now.Unix() || st.Revision != draft.Revision {
		t.Fatal("partial scan changed the inbox")
	}
	now = now.Add(time.Minute)
	if _, err = s.syncInbox(ctx, db, actor, scan); err != nil {
		t.Fatal(err)
	}
	if st := mark(first, b, 1); st.SyncError || st.LastSync != now.Unix() || st.Revision == draft.Revision {
		t.Fatal("late arrival marked read by stale tab")
	}
	count("okwhip_amanda_inbox WHERE next_sync=500 AND draft_revision=1", 1)
	count("okwhip_amanda_messages", 4)
}

func TestAmandaInboxUnreadPriorityPostgres(t *testing.T) {
	db, exec, _ := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const actor int64 = 7
	first := fmt.Sprintf("ws-%032x", 1)
	now := time.Now().Unix()
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 SELECT 'ws-' || lpad(to_hex(i),32,'0'),'buyer@vendor.invalid','vendor.invalid',?,?,?,'accepted',?,'{}',7 FROM generate_series(1,101) i`, outreachsmtp.AmandaEmail, now, now, now)
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for i := 1; i <= 101; i++ {
			ref := fmt.Sprintf("ws-%032x", i)
			key := messageKey{actor, ref, ref, "in", "in:" + ref, now - 500 + int64(i*2)}
			if _, err := key.insert(ctx, tx, letter{Subject: "Question", Body: "Test"}); err != nil {
				return err
			}
		}
		for i := 0; i < 51; i++ {
			key := messageKey{actor, first, first, "out", fmt.Sprintf("out:%d", i), now - 497}
			if _, err := key.insert(ctx, tx, letter{Subject: "Answer", Body: "Test"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO okwhip_amanda_reads(actor,thread_ref,through_id)
 SELECT actor,thread_ref,id FROM okwhip_amanda_messages WHERE thread_ref<>?`, first)
	list, err := liveAmanda().conversations(ctx, db, actor, AmandaThreadsInput{}, nil)
	if err != nil || len(list.Threads) != 100 {
		t.Fatalf("thread pagination: %v", err)
	}
	thread := list.Threads[0]
	if thread.ID != first || thread.Unread != 1 || len(thread.Messages) != 50 || thread.Messages[0].Direction != "in" || thread.DraftState != "" || thread.Draft != "" {
		t.Fatal("buried unread missing or stale draft shown")
	}
	if _, err = AmandaInbox(ctx, db, actor, AmandaInboxInput{"read", first, thread.Messages[49].ID}); err == nil {
		t.Fatal("outbound ID cleared the badge")
	}
	if st, err := AmandaInbox(ctx, db, actor, AmandaInboxInput{"read", first, thread.Messages[0].ID}); err != nil || st.Unread != 0 {
		t.Fatal("could not clear unread marker")
	}
}
