package outreach

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func personalizedDraft() AmandaDraft {
	return AmandaDraft{
		ReviewID: 1, BatchReviewed: true,
		Recipients: []string{"Buyer@east.invalid", "chef@west.invalid"},
		Subject:    "Catalogue for {{company}}", Body: "Hello {{contact}}, here is our catalogue.",
		Personalized: []AmandaPersonalized{
			{Recipient: "Buyer@east.invalid", Subject: "Catalogue for East", Body: "Hello Taylor,\nWould you like the product sheet?"},
			{Recipient: "chef@west.invalid", Subject: "Samples for West", Body: "Hello Sam,\nWhich sample would you prefer?"},
		},
	}
}

func TestAmandaPersonalizedValidation(t *testing.T) {
	if err := validateDraft(personalizedDraft()); err != nil {
		t.Fatal(err)
	}
	uniform := personalizedDraft()
	uniform.Personalized = nil
	uniform.Subject, uniform.Body = "Catalogue", "Hello, this is Amanda."
	raw, err := json.Marshal(uniform)
	if err != nil || strings.Contains(string(raw), "personalized") || validateDraft(uniform) != nil {
		t.Fatal("uniform draft must retain the original contract")
	}
	for label, edit := range map[string]func(*AmandaDraft){
		"unexpanded template": func(d *AmandaDraft) { d.Personalized = nil },
		"empty list":          func(d *AmandaDraft) { d.Personalized = []AmandaPersonalized{} },
		"partial list":        func(d *AmandaDraft) { d.Personalized = d.Personalized[:1] },
		"extra copy":          func(d *AmandaDraft) { d.Personalized = append(d.Personalized, d.Personalized[1]) },
		"address case":        func(d *AmandaDraft) { d.Personalized[0].Recipient = "buyer@east.invalid" },
		"swapped copies":      func(d *AmandaDraft) { slices.Reverse(d.Personalized) },
		"missing subject":     func(d *AmandaDraft) { d.Personalized[0].Subject = "" },
		"header injection":    func(d *AmandaDraft) { d.Personalized[0].Subject += "\r\nBcc: buyer@east.invalid" },
		"long subject":        func(d *AmandaDraft) { d.Personalized[1].Subject = strings.Repeat("文", 161) },
		"trailing blank":      func(d *AmandaDraft) { d.Personalized[1].Body += " " },
		"body byte limit":     func(d *AmandaDraft) { d.Personalized[0].Body = strings.Repeat("文", 10667) },
		"missing company":     func(d *AmandaDraft) { d.Personalized[0].Subject += " {{ Company }}" },
		"missing contact":     func(d *AmandaDraft) { d.Personalized[1].Body += " {{contact}}" },
	} {
		t.Run(label, func(t *testing.T) {
			d := personalizedDraft()
			edit(&d)
			if err := validateDraft(d); err == nil {
				t.Fatal("unsafe draft accepted")
			}
		})
	}
}

func TestAmandaPersonalizedSize(t *testing.T) {
	d := AmandaDraft{ReviewID: 1, BatchReviewed: true, Subject: "Subject", Body: "Common text"}
	for i := range 25 {
		address := fmt.Sprintf("buyer%d@east.invalid", i)
		d.Recipients = append(d.Recipients, address)
		d.Personalized = append(d.Personalized, AmandaPersonalized{Recipient: address, Subject: "Subject", Body: strings.Repeat("x", 32000)})
	}
	raw, err := json.Marshal(d.Personalized)
	if err != nil {
		t.Fatal(err)
	}
	last := &d.Personalized[len(d.Personalized)-1]
	last.Body = last.Body[:len(last.Body)-(len(raw)-maxPersonalizedBytes)]
	if err = validateDraft(d); err != nil {
		t.Fatalf("exact byte limit rejected: %v", err)
	}
	// A literal ampersand expands under encoding/json, even at the same text length.
	last.Body = last.Body[:len(last.Body)-1] + "&"
	if validateDraft(d) == nil {
		t.Fatal("oversized encoded preview accepted")
	}
}

func TestAmandaPersonalizedPostgres(t *testing.T) {
	db, _, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const owner int64 = 7
	ctx := context.Background()
	d := personalizedDraft()
	review, err := bulkmail.SubmitManualReview(ctx, db, owner, bulkmail.ManualReviewInput{
		Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = review.ID
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var sent []outreachsmtp.Message
	s := amandaService{
		now: func() time.Time { return now },
		send: func(_ context.Context, msg outreachsmtp.Message) error {
			sent = append(sent, msg)
			return nil
		},
	}
	p, err := s.preview(ctx, db, owner, d)
	if err != nil || !p.Enabled || !slices.Equal(p.Personalized, d.Personalized) || p.Subject != d.Subject || p.Body != d.Body {
		t.Fatalf("preview mismatch: %v", err)
	}
	zero, one := 0, 1
	confirm := AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Confirmed: true, Index: &zero}
	blocked := func(label string, actor int64, c AmandaConfirm) {
		t.Helper()
		before := len(sent)
		if _, err := s.dispatch(ctx, db, actor, c); err == nil || len(sent) != before {
			t.Fatalf("%s did not stop before SMTP", label)
		}
		count("okwhip_outreach_deliveries", before)
	}
	blocked("other actor", owner+1, confirm)
	change := confirm
	change.Confirmed = false
	blocked("unconfirmed", owner, change)
	change = confirm
	change.Index = &one
	blocked("skipped first envelope", owner, change)
	change = confirm
	change.Personalized = slices.Clone(d.Personalized)
	change.Personalized[1].Body += " New text."
	blocked("different body in the second envelope", owner, change)
	change = confirm
	change.Subject += " changed"
	blocked("changed shared subject", owner, change)
	change = confirm
	change.Personalized = slices.Clone(d.Personalized)
	change.Recipients = slices.Clone(d.Recipients)
	slices.Reverse(change.Personalized)
	slices.Reverse(change.Recipients)
	blocked("reordered addresses and matching copy", owner, change)
	if len(sent) != 0 {
		t.Fatal("preview dispatched mail")
	}
	count("okwhip_amanda_messages", 0)
	for i, expected := range d.Personalized {
		confirm.Index = &i
		if i == 1 {
			now = now.Add(15 * time.Minute)
			change = confirm
			change.Personalized = slices.Clone(d.Personalized)
			change.Personalized[0].Subject += " edited"
			blocked("changed first envelope after acceptance", owner, change)
		}
		receipt, err := s.dispatch(ctx, db, owner, confirm)
		if err != nil || receipt.State != "accepted" || receipt.Recipient != expected.Recipient || len(sent) != i+1 {
			t.Fatalf("envelope %d not accepted: %v", i, err)
		}
		msg := sent[i]
		if msg.To != expected.Recipient || msg.Subject != expected.Subject || msg.Body != expected.Body || msg.AutoReply ||
			msg.Email != outreachsmtp.AmandaEmail || msg.UnsubscribeURL == "" || msg.Reference != receipt.Reference {
			t.Fatalf("wrong text or envelope for position %d", i)
		}
		row, err := db.GetOne(ctx, "SELECT * FROM okwhip_amanda_messages WHERE actor=? AND delivery_ref=?", owner, receipt.Reference)
		if err != nil || row.IsEmpty() {
			t.Fatalf("missing history: %v", err)
		}
		stored, err := readLetter(row)
		if err != nil || stored.Subject != msg.Subject || stored.Body != msg.Body {
			t.Fatal("history differs from sent copy")
		}
		blocked("replay", owner, confirm)
	}
	if sent[0].UnsubscribeURL == sent[1].UnsubscribeURL {
		t.Fatal("shared unsubscribe URL")
	}
	count("okwhip_amanda_messages", 2)
	count("okwhip_bulk_campaigns", 0)
}
