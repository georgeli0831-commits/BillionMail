package outreach

import (
	"context"
	"errors"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func TestAmandaWorkerPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	t.Setenv("BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE", "")
	const actor int64 = 7
	ctx := context.Background()
	exec("CREATE TABLE account(account_id bigint,status integer)")
	exec("CREATE TABLE role(role_id bigint,status integer,role_name text)")
	exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
	exec("INSERT INTO account VALUES(7,1)")
	exec("INSERT INTO role VALUES(1,1,'admin')")
	exec("INSERT INTO account_role VALUES(7,1)")
	now := time.Now().UTC()
	if !claimInboxScan(ctx, db, actor, now.Unix()) || claimInboxScan(ctx, db, actor, now.Unix()+119) || claimInboxScan(ctx, db, actor+1, now.Unix()+120) || !claimInboxScan(ctx, db, actor, now.Unix()+120) {
		t.Fatal("lease")
	}
	const root = "ws-00000000000000000000000000000033"
	const second = "ws-00000000000000000000000000000034"
	for _, r := range []string{root, second} {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor) VALUES(?,'buyer@vendor.invalid','vendor.invalid',?,?,?,'accepted',?,'{}',7)`, r, outreachsmtp.AmandaEmail, now.Unix(), now.Unix(), now.Unix())
	}
	const preset = "Thank you. We will review your question."
	sent := 0
	svc := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		sent++
		if m.To != "buyer@vendor.invalid" || m.Body != preset || m.InReplyTo != "<new@vendor.invalid>" || !m.AutoReply {
			t.Fatal("wrong automatic envelope")
		}
		return nil
	}}
	receive := func(ref, id, body string, stamp int64) {
		t.Helper()
		_, err := svc.syncInbox(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
			if addr, err := lookup(ref); err != nil || addr != "buyer@vendor.invalid" {
				t.Fatal("receipt lost")
			}
			return syntheticReplies(c, []outreachsmtp.AmandaInbound{{Reference: ref, Sender: "buyer@vendor.invalid", Subject: "Question", MessageID: "<" + id + "@vendor.invalid>", Body: body, ReceivedAt: stamp}}), nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	receive(root, "manual", "Old message", now.Unix()-50)
	count("okwhip_amanda_preset_queue", 0)
	input := AmandaPreferenceInput{Action: "save", Mode: "preset", Presets: []AmandaPreset{{Name: "Received", Body: preset}}, Confirmed: true}
	p, err := AmandaPreferences(ctx, db, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	now = time.Unix(p.Since+20, 0).UTC()
	receive(second, "old", "Old mail found late", p.Since-3)
	receive(second, "hold", "Not interested", now.Unix())
	count("okwhip_amanda_preset_queue", 0)
	// Even a recent arrival in the last batch of a UID reset must not arm
	// automation. The following normal poll may enqueue once as before.
	_, err = svc.syncInbox(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, _ outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		return outreachsmtp.AmandaScan{Cursor: outreachsmtp.AmandaCursor{UIDValidity: 8, LastUID: 200}, Scanned: 200, Unmatched: 200, More: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	count("okwhip_amanda_inbox WHERE backlog AND uid_validity=8 AND last_uid=200", 1)
	_, err = svc.syncInbox(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, _ outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		c.LastUID++
		return outreachsmtp.AmandaScan{Cursor: c, Scanned: 1, Replies: []outreachsmtp.AmandaInbound{{Reference: root, Sender: "buyer@vendor.invalid", Subject: "Question", MessageID: "<tail@vendor.invalid>", Body: "Can we discuss?", ReceivedAt: now.Unix()}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	count("okwhip_amanda_inbox WHERE NOT backlog AND uid_validity=8 AND last_uid=201", 1)
	count("okwhip_amanda_preset_queue", 0)
	receive(root, "new", "Can you help?", now.Unix())
	receive(root, "new", "Can you help?", now.Unix())
	count("okwhip_amanda_preset_queue", 1)
	svc.sendPendingPresets(ctx, db, actor)
	if sent != 1 {
		t.Fatal("missing automatic acknowledgement")
	}
	count("okwhip_outreach_deliveries WHERE evidence->>'automatic'='true' AND state='accepted'", 1)
	now = now.Add(60 * time.Second)
	receive(root, "again", "Another question", now.Unix())
	svc.sendPendingPresets(ctx, db, actor)
	if sent != 1 {
		t.Fatal("24h loop guard failed")
	}
	receive(second, "late", "New request", now.Unix())
	job, err := svc.takePreset(ctx, db, actor)
	if err != nil || job.ID == 0 {
		t.Fatal("queue unavailable")
	}
	_, err = AmandaPreferences(ctx, db, actor, AmandaPreferenceInput{Action: "save", Mode: "manual", Version: p.Version, Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = svc.replyDecision(ctx, db, actor, AmandaReplyInput{ThreadID: job.Thread}, "", &job)
	if !errors.Is(err, ErrPaused) || sent != 1 {
		t.Fatal("disable did not cancel stale work", err)
	}
	exec("UPDATE account SET status=0")
	if claimInboxScan(ctx, db, actor, now.Unix()+400) {
		t.Fatal("disabled account retained access")
	}
	count("okwhip_amanda_preset_queue", 0)
	count("okwhip_outreach_deliveries", 3)
	receive(second, "stop", "Please unsubscribe me", now.Unix())
	count("okwhip_suppressions WHERE source='mail_unsubscribe'", 1)
	count("okwhip_amanda_preset_queue", 0)
}

func TestAmandaStopRequest(t *testing.T) {
	for _, s := range []string{"STOP", "Unsubscribe me", "do not contact", "please remove me", "退订", "不再联系，请勿扰"} {
		if !holdAutomatic(letter{Body: s}) {
			t.Fatal("automatic response to decline")
		}
	}
	if holdAutomatic(letter{Body: "Hello\n> To stop receiving these emails, reply \"unsubscribe\" or use this link:"}) {
		t.Fatal("ordinary quoted footer")
	}
}
