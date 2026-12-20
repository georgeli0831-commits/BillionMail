package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/strictjson"
	"github.com/google/uuid"
)

func TestAmandaBatchDraftProtection(t *testing.T) {
	synthetic(t)
	sample := personalizedDraft()
	d := batchContent{Draft: AmandaBatchText{Recipients: sample.Recipients, Subject: sample.Subject, Body: sample.Body, Individual: true, Copies: sample.Personalized}}
	if !d.valid(sample.Recipients) {
		t.Fatal("editable draft refused")
	}
	key := batchAAD(7, "[1,2]", 5, 123)
	raw, err := sealAmandaDraft(d, key)
	if err != nil || strings.Contains(raw, "Taylor") || strings.Contains(raw, "east.invalid") {
		t.Fatal("private draft exposed")
	}
	var got batchContent
	if openAmandaDraft(raw, key, &got) != nil || !reflect.DeepEqual(got, d) {
		t.Fatal("round trip")
	}
	for _, wrong := range [][]byte{batchAAD(8, "[1,2]", 5, 123), batchAAD(7, "[2,1]", 5, 123), batchAAD(7, "[1,2]", 6, 123), batchAAD(7, "[1,2]", 5, 124)} {
		if openAmandaDraft(raw, wrong, &got) == nil {
			t.Fatal("draft transferred between owners, lists or versions")
		}
	}
	for _, bad := range []string{`"actor":7`, `"confirmed":true`, `"attempted":[]`, `"fingerprint":"x"`, `"draft":{"batch_reviewed":true}`, `"draft":{"copies":[{"Recipient":"other"}]}`} {
		if strictjson.DecodeNested([]byte(`{"action":"save",`+bad+`}`), &AmandaBatchDraftInput{}) == nil {
			t.Fatal("accepted non-draft field")
		}
	}
	if d.valid([]string{"buyer@east.invalid", "chef@west.invalid"}) {
		t.Fatal("changed delivery casing")
	}
	for _, state := range []string{"sending", "accepted", "unknown", "rejected"} {
		if err := d.change(AmandaBatchDraftInput{Action: "mark", Recipient: sample.Recipients[0]}, sample.Recipients, []AmandaReceipt{{Recipient: sample.Recipients[0], State: state}}); !errors.Is(err, ErrSelection) {
			t.Fatal("repeated receipt")
		}
	}
	mark := AmandaBatchDraftInput{Action: "mark", Recipient: sample.Recipients[1]}
	if d.change(mark, sample.Recipients, nil) != nil || d.change(mark, sample.Recipients, nil) == nil {
		t.Fatal("missing acknowledgement retried")
	}
	revised := d.Draft
	if d.change(AmandaBatchDraftInput{Action: "save", Draft: &revised}, sample.Recipients, nil) == nil {
		t.Fatal("stale selection restored an attempt")
	}
	revised.Recipients = sample.Recipients[:1]
	if d.change(AmandaBatchDraftInput{Action: "save", Draft: &revised}, sample.Recipients, nil) != nil || !slices.Equal(d.Attempted, sample.Recipients[1:]) {
		t.Fatal("lost attempt after edits")
	}
	blob, _ := json.Marshal(AmandaBatchDraftData{Draft: &revised})
	if strings.Contains(string(blob), "confirmed") || strings.Contains(string(blob), "fingerprint") {
		t.Fatal("approval persisted")
	}
}

func TestAmandaBatchDraftPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	const table = "okwhip_amanda_batch_drafts"
	sample := personalizedDraft()
	var ids []int64
	for _, email := range sample.Recipients {
		review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: email, IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, review.ID)
	}
	zero, one, two := int64(0), int64(1), int64(2)
	text := AmandaBatchText{Recipients: sample.Recipients, Subject: sample.Subject, Body: sample.Body, Individual: true, Copies: sample.Personalized}
	save := AmandaBatchDraftInput{Action: "save", ReviewIDs: ids, Version: &zero, Draft: &text}
	get := AmandaBatchDraftInput{Action: "get", ReviewIDs: ids}
	if _, err := AmandaBatchDraft(ctx, db, actor, save); err == nil {
		t.Fatal("disabled owner channel")
	}
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	if _, err := AmandaBatchDraft(ctx, db, actor+1, get); err == nil {
		t.Fatal("other actor")
	}
	if _, err := AmandaBatchDraft(ctx, db, actor, save); err != nil {
		t.Fatal(err)
	}
	if _, err := AmandaBatchDraft(ctx, db, actor, save); !errors.Is(err, ErrComposeDraftChanged) {
		t.Fatal("stale write")
	}
	list, err := AmandaBatchDraft(ctx, db, actor, AmandaBatchDraftInput{Action: "list"})
	if err != nil || len(list.Recent) != 1 || !slices.Equal(list.Recent[0].ReviewIDs, ids) {
		t.Fatalf("combined list not discoverable: %v", err)
	}
	count(table+" WHERE content LIKE '%Taylor%' OR content LIKE '%east.invalid%'", 0)
	mark := AmandaBatchDraftInput{Action: "mark", ReviewIDs: ids, Version: &one, Recipient: sample.Recipients[0]}
	if _, err := AmandaBatchDraft(ctx, db, actor, mark); err != nil {
		t.Fatal(err)
	}
	restored, err := AmandaBatchDraft(ctx, db, actor, get)
	if err != nil || !reflect.DeepEqual(restored.Draft, &text) || !slices.Equal(restored.Attempted, sample.Recipients[:1]) || !slices.Equal(restored.Eligible, sample.Recipients) {
		t.Fatalf("checkpoint recovery: %v", err)
	}
	mark.Version = &two
	if _, err := AmandaBatchDraft(ctx, db, actor, mark); !errors.Is(err, ErrSelection) {
		t.Fatalf("duplicated pending submission: %v", err)
	}
	get.ReviewIDs = []int64{ids[1], ids[0]}
	if different, err := AmandaBatchDraft(ctx, db, actor, get); err != nil || different.Version != 0 || different.Draft != nil {
		t.Fatal("changed ordered list recovered text")
	}
	get.ReviewIDs = ids
	exec("UPDATE " + table + " SET updated_at=updated_at+1")
	if result, err := AmandaBatchDraft(ctx, db, actor, get); !errors.Is(err, ErrUnavailable) || result.Draft != nil {
		t.Fatal("tampering ignored")
	}
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_amanda_messages", 0)
}
