package outreach

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func reviewedDesign() *outreachsmtp.Design {
	return &outreachsmtp.Design{Theme: "forest", Blocks: []outreachsmtp.DesignBlock{
		{Kind: "letter"}, {Kind: "whatsapp", Text: "Chat now", Href: "https://wa.me/12025550108?text=Hello"},
	}}
}

func TestAmandaDesignDraft(t *testing.T) {
	synthetic(t)
	d := personalizedDraft()
	raw, err := json.Marshal(d)
	if err != nil || strings.Contains(string(raw), "design") {
		t.Fatal("plaintext contract changed")
	}
	d.Design = reviewedDesign()
	saved := AmandaComposeDraftData{Channel: "amanda", Version: 3, UpdatedAt: 54321, BodyMode: "plain", Design: d.Design}
	batch := batchContent{Draft: AmandaBatchText{Recipients: d.Recipients, Subject: d.Subject, Body: d.Body, Individual: true, Copies: d.Personalized, Design: d.Design}}
	if validateDraft(d) != nil || !saved.valid() || !batch.valid(d.Recipients) {
		t.Fatal("valid design blocked")
	}
	sealed, err := saved.seal(7)
	got := AmandaComposeDraftData{Channel: "amanda", Version: 3, UpdatedAt: 54321}
	if err != nil || strings.Contains(sealed, "wa.me") || got.open(7, sealed) != nil || !reflect.DeepEqual(saved, got) {
		t.Fatal("design draft storage")
	}
	single := saved
	single.Channel = "single"
	if single.valid() {
		t.Fatal("misrouted design")
	}
	d.Design.Blocks[1].Href = "javascript:alert(1)"
	if validateDraft(d) == nil || saved.valid() || batch.valid(d.Recipients) {
		t.Fatal("invalid design accepted")
	}
}

func TestAmandaDesignPostgres(t *testing.T) {
	db, _, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	ctx := context.Background()
	d := personalizedDraft()
	d.Design = reviewedDesign()
	review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = review.ID
	v := int64(0)
	compose := AmandaComposeDraftInput{Action: "save", Channel: "amanda", Version: &v, BodyMode: "plain", Body: d.Body, Design: d.Design}
	if _, err = AmandaComposeDraft(ctx, db, actor, compose); err != nil {
		t.Fatal(err)
	}
	stored, err := AmandaComposeDraft(ctx, db, actor, AmandaComposeDraftInput{Action: "get", Channel: "amanda"})
	if err != nil || !reflect.DeepEqual(stored.Design, d.Design) {
		t.Fatalf("compose read %v", err)
	}
	batch := AmandaBatchDraftInput{Action: "save", ReviewIDs: []int64{d.ReviewID}, Version: &v, Draft: &AmandaBatchText{
		Recipients: d.Recipients, Subject: d.Subject, Body: d.Body, Individual: true, Copies: d.Personalized, Design: d.Design,
	}}
	if _, err = AmandaBatchDraft(ctx, db, actor, batch); err != nil {
		t.Fatal(err)
	}
	saved, err := AmandaBatchDraft(ctx, db, actor, AmandaBatchDraftInput{Action: "get", ReviewIDs: batch.ReviewIDs})
	if err != nil || !reflect.DeepEqual(saved.Draft, batch.Draft) {
		t.Fatalf("batch read %v", err)
	}
	var sent []outreachsmtp.Message
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		sent = append(sent, m)
		return nil
	}}
	p, err := s.preview(ctx, db, actor, d)
	if err != nil || !p.Enabled || !reflect.DeepEqual(p.Design, d.Design) {
		t.Fatalf("preview %v", err)
	}
	i := 0
	c := AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Index: &i, Confirmed: true}
	for _, edit := range []func(*AmandaConfirm){
		func(c *AmandaConfirm) { c.Design.Theme = "clay" },
		func(c *AmandaConfirm) { c.Design.Blocks[1].Href = "https://wa.me/12025550109" },
		func(c *AmandaConfirm) {
			c.Design.Blocks[0], c.Design.Blocks[1] = c.Design.Blocks[1], c.Design.Blocks[0]
		},
		func(c *AmandaConfirm) { c.Design = nil },
		func(c *AmandaConfirm) { c.Confirmed = false },
	} {
		bad := c
		bad.Design = reviewedDesign()
		edit(&bad)
		if _, err = s.dispatch(ctx, db, actor, bad); err == nil || len(sent) != 0 {
			t.Fatal("unreviewed design reached transport")
		}
	}
	count("okwhip_outreach_deliveries", 0)
	for index, copy := range d.Personalized {
		if index > 0 {
			now = now.Add(time.Minute)
		}
		c.Index = &index
		receipt, err := s.dispatch(ctx, db, actor, c)
		if err != nil || len(sent) != index+1 || sent[index].Body != copy.Body || !reflect.DeepEqual(sent[index].Design, d.Design) {
			t.Fatalf("selected copy mismatch %v", err)
		}
		row, err := db.GetOne(ctx, "SELECT * FROM okwhip_amanda_messages WHERE actor=? AND delivery_ref=?", actor, receipt.Reference)
		if err != nil || row.IsEmpty() {
			t.Fatal("missing private copy")
		}
		l, err := readLetter(row)
		if err != nil || l.Body != sent[index].PlainBody() || !strings.Contains(l.Body, d.Design.Blocks[1].Href) {
			t.Fatal("wrong fallback in history")
		}
	}
	count("okwhip_outreach_deliveries", 2)
	count("okwhip_amanda_tracking", 0)
	report, err := AmandaEngagement(ctx, db, actor, AmandaSendIndexInput{})
	if err != nil || len(report.Rows) != 2 || report.Rows[0].Tracked || report.Rows[1].Tracked {
		t.Fatal("untracked history", err)
	}
}
