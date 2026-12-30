package outreach

import (
	"context"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaCampaignRules(t *testing.T) {
	d := personalizedDraft()
	d.Variants = []string{"B", "A"}
	if !d.validCampaign() {
		t.Fatal("experiments without tracking must work")
	}
	for _, vs := range [][]string{{}, {"A"}, {"A", "A"}, {"B", "C"}, {"A", "C"}, {"A", "E"}, {"A", "BB"}} {
		d.Variants = vs
		if d.validCampaign() {
			t.Fatalf("accepted %v", vs)
		}
	}
	d.Recipients = append(d.Recipients, "a@a.invalid", "b@b.invalid")
	d.Personalized = append(d.Personalized, AmandaPersonalized{}, AmandaPersonalized{})
	d.Variants = []string{"A", "A", "B", "A"}
	if d.validCampaign() {
		t.Fatal("unbalanced")
	}
	d.Variants = []string{"D", "C", "A", "B"}
	if !d.validCampaign() {
		t.Fatal("balanced")
	}
	d.Channel = "fallback"
	if d.validCampaign() {
		t.Fatal("unknown channel")
	}
	d.Channel = directMail
	d.StopAt = 100
	if d.validCampaign() {
		t.Fatal("deadline without schedule")
	}
	d.SendAt = 100
	if d.validCampaign() {
		t.Fatal("empty window")
	}
	d.StopAt += 9 * 3600
	if !d.validCampaign() || d.expired(time.Unix(d.StopAt-1, 0)) || !d.expired(time.Unix(d.StopAt, 0)) {
		t.Fatal("deadline")
	}
	d.StopAt = 253402300800
	if d.validCampaign() {
		t.Fatal("invalid calendar date")
	}
}

func TestAmandaCampaignPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	const actor int64 = 7
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	d := personalizedDraft()
	d.Design = reviewedDesign()
	d.Tracking = true
	d.Variants = []string{"A", "B"}
	d.Channel = directMail
	review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = review.ID
	ready := false
	var sent []outreachsmtp.Message
	s := amandaService{now: func() time.Time { return now }, send: func(context.Context, outreachsmtp.Message) error { t.Fatal("unexpected fallback"); return nil }, directReady: func() bool { return ready }, direct: func(_ context.Context, m outreachsmtp.Message) error {
		if m.Credential != "" || m.Tracking == nil || m.Email != outreachsmtp.AmandaEmail {
			t.Fatal("unexpected credentials or missing tracking")
		}
		sent = append(sent, m)
		return nil
	}}
	preview := func() AmandaPreview {
		t.Helper()
		p, e := s.preview(ctx, db, actor, d)
		if e != nil {
			t.Fatal(e)
		}
		if p.Channel != directMail || p.DirectMailFrom != outreachsmtp.DirectMailFrom || p.DirectMailReady != ready || p.ReplyTo != outreachsmtp.AmandaEmail || strings.Join(p.Variants, "") != "AB" {
			t.Fatal("preview mismatch")
		}
		return p
	}
	ready = true
	for i, address := range d.Recipients {
		if p := preview(); p.Enabled || !strings.Contains(p.BlockReason, "订阅") || len(p.MissingSubscriptions) != 2-i || p.MissingSubscriptions[0] != i {
			t.Fatal("missing consent was accepted")
		}
		if _, e := bulkmail.RecordConsent(ctx, db, actor, bulkmail.ConsentInput{Email: address, Source: "confirmed_form", Reference: "Synthetic newsletter subscription", OccurredAt: time.Now().Add(-time.Hour).Unix(), Explicit: true}); e != nil {
			t.Fatal(e)
		}
	}
	ready = false
	offline := preview()
	if offline.Enabled || !strings.Contains(offline.BlockReason, "配置") {
		t.Fatal("enabled without setup")
	}
	ready = true
	p := preview()
	if !p.Enabled {
		t.Fatal(p.BlockReason)
	}
	i := 0
	c := AmandaConfirm{AmandaDraft: d, Index: &i, Confirmed: true, Fingerprint: offline.Fingerprint}
	reject := func() {
		t.Helper()
		if _, e := s.dispatch(ctx, db, actor, c); e == nil || len(sent) != 0 {
			t.Fatal("changed approval accepted")
		}
	}
	reject()
	c.Fingerprint = p.Fingerprint
	c.Channel = ""
	reject()
	c.Channel = directMail
	c.Variants = []string{"B", "A"}
	reject()
	c.Variants = d.Variants
	ready = false
	reject()
	ready = true
	count("okwhip_amanda_tracking", 0)
	for i = 0; i < len(d.Recipients); i++ {
		if r, e := s.dispatch(ctx, db, actor, c); e != nil || r.State != "accepted" {
			t.Fatalf("delivery %d: %v, %v", i, r, e)
		}
		if i == 0 {
			i++
			if _, e := s.dispatch(ctx, db, actor, c); e != errBatchInterval || len(sent) != 1 {
				t.Fatalf("DirectMail bypassed the interval: %v", e)
			}
			i--
			now = now.Add(time.Minute)
		}
		if len(sent) != i+1 || sent[i].Subject != d.Personalized[i].Subject {
			t.Fatal("wrong assignment")
		}
	}
	report, e := AmandaEngagement(ctx, db, actor, AmandaSendIndexInput{})
	if e != nil || len(report.Rows) != 2 {
		t.Fatal("report", e)
	}
	for _, r := range report.Rows {
		if r.Channel != directMail || r.CampaignID != sent[0].Reference || !r.Tracked || !((strings.EqualFold(r.Recipient, d.Recipients[0]) && r.Variant == "A") || (strings.EqualFold(r.Recipient, d.Recipients[1]) && r.Variant == "B")) {
			t.Fatal("missing channel or assignment")
		}
	}

	exec("CREATE TABLE account (account_id bigint,status int)")
	exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
	exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
	exec("INSERT INTO account VALUES (7,1)")
	exec("INSERT INTO role VALUES(1,1,'admin')")
	exec("INSERT INTO account_role VALUES(7,1)")
	d.SendAt = now.Add(time.Hour).Unix()
	d.StopAt = d.SendAt + 60
	p = preview()
	if !p.Enabled || p.StopAt != d.StopAt {
		t.Fatal("deadline preview", p.BlockReason)
	}
	req := AmandaScheduleRequest{Action: "create", Confirmed: true, Fingerprint: p.Fingerprint, Draft: &d}
	d.StopAt++
	if _, e := s.schedule(ctx, db, actor, req); e == nil {
		t.Fatal("changed deadline accepted")
	}
	d.StopAt--
	if _, e := s.schedule(ctx, db, actor, req); e != nil {
		t.Fatal(e)
	}
	now = time.Unix(d.SendAt, 0).UTC()
	original := s.direct
	s.direct = func(ctx context.Context, m outreachsmtp.Message) error {
		now = time.Unix(d.StopAt, 0).UTC()
		return original(ctx, m)
	}
	s.runScheduled(ctx, db, actor)
	s.runScheduled(ctx, db, actor)
	list, e := s.schedule(ctx, db, actor, AmandaScheduleRequest{Action: "list"})
	if e != nil || len(list.Items) != 1 {
		t.Fatal("schedule", e)
	}
	j := list.Items[0]
	if len(sent) != 3 || j.Accepted != 1 || j.State != "stopped" || j.StopAt != d.StopAt || j.Channel != directMail || !strings.Contains(j.Reason, "截止") {
		t.Fatalf("deadline not honored: %+v; calls %d", j, len(sent))
	}
}
