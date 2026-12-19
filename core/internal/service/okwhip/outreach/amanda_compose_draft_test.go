package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/strictjson"
)

func TestAmandaComposeDraftContract(t *testing.T) {
	const valid = `{"action":"save","channel":"single","version":0,"subject":"Sample","body":"<p>Draft</p>","body_mode":"html","template_id":3,"name":"Initial","include_logo":true}`
	var in AmandaComposeDraftInput
	if strictjson.Decode([]byte(valid), &in) != nil || in.Version == nil || *in.Version != 0 || !in.IncludeLogo || in.TemplateID != 3 {
		t.Fatal("cannot read explicit initial version and template")
	}
	for _, extra := range []string{`"actor":1`, `"from":"unknown"`, `"sender":"unknown"`, `"recipients":[]`, `"recipient":"other"`, `"email":"other"`, `"review_ids":[]`, `"review_id":2`, `"confirmed":true`, `"batch_reviewed":true`, `"fingerprint":"proof"`, `"updated_at":1`, `"Body":"alias"`, `"version":2`} {
		if strictjson.Decode([]byte(valid[:len(valid)-1]+","+extra+"}"), &AmandaComposeDraftInput{}) == nil {
			t.Fatal("draft accepted a duplicate, alias or unauthorized field")
		}
	}
	for _, version := range []string{"null", "-2.1", `"0"`, "false"} {
		if strictjson.Decode([]byte(strings.Replace(valid, `"version":0`, `"version":`+version, 1)), &AmandaComposeDraftInput{}) == nil {
			t.Fatal("draft accepted invalid version")
		}
	}
	raw, err := json.Marshal(AmandaComposeDraftData{})
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 9 {
		t.Fatal("unexpected draft schema")
	}
	for _, key := range []string{"channel", "version", "subject", "body", "body_mode", "template_id", "name", "include_logo", "updated_at"} {
		if fields[key] == nil {
			t.Fatal("incomplete draft response")
		}
	}
}

func TestAmandaComposeDraftValidation(t *testing.T) {
	for _, good := range []AmandaComposeDraftData{
		{Channel: "single", BodyMode: "template"},
		{Channel: "single", BodyMode: "plain", Body: "\t Note\r\n\n"},
		{Channel: "single", BodyMode: "html", TemplateID: 7, Name: strings.Repeat("名", 80), Subject: strings.Repeat("题", 200), Body: strings.Repeat("🙂", 150000), IncludeLogo: true},
		{Channel: "amanda", BodyMode: "plain", Subject: strings.Repeat("题", 160), Body: strings.Repeat("信", 32000)},
	} {
		if !good.valid() {
			t.Fatal("valid empty or multibyte draft refused")
		}
	}
	for _, bad := range []AmandaComposeDraftData{
		{Channel: "other", BodyMode: "plain"}, {Channel: "single", BodyMode: "markdown"}, {Channel: "single", BodyMode: "template", TemplateID: -1},
		{Channel: "single", BodyMode: "plain", Name: strings.Repeat("名", 81)}, {Channel: "single", BodyMode: "plain", Subject: strings.Repeat("题", 201)},
		{Channel: "single", BodyMode: "html", Body: strings.Repeat("文", 150001)}, {Channel: "amanda", BodyMode: "plain", Body: strings.Repeat("文", 32001)},
		{Channel: "amanda", BodyMode: "plain", Subject: strings.Repeat("题", 161)}, {Channel: "amanda", BodyMode: "plain", Name: "name"},
		{Channel: "amanda", BodyMode: "plain", TemplateID: 2}, {Channel: "amanda", BodyMode: "plain", IncludeLogo: true},
		{Channel: "amanda", BodyMode: "template"}, {Channel: "amanda", BodyMode: "html"},
		{Channel: "single", BodyMode: "plain", Subject: "test\r\ncc: injected"}, {Channel: "single", BodyMode: "html", Body: "\x00"},
		{Channel: "amanda", BodyMode: "plain", Body: "\xff"},
	} {
		if bad.valid() {
			t.Fatal("invalid draft accepted")
		}
	}
	initial, negative, overflow := int64(0), int64(-1), int64(math.MaxInt64)
	for _, bad := range []AmandaComposeDraftInput{
		{}, {Action: "dispatch", Channel: "single"}, {Action: "get", Channel: "other"},
		{Action: "get", Channel: "amanda", Version: &initial}, {Action: "get", Channel: "single", Subject: "unexpected"},
		{Action: "save", Channel: "single", BodyMode: "html"},
		{Action: "save", Channel: "single", BodyMode: "plain", Version: &negative},
		{Action: "save", Channel: "single", BodyMode: "template", Version: &overflow},
		{Action: "save", Channel: "amanda", BodyMode: "html", Version: &initial},
	} {
		if _, err := AmandaComposeDraft(context.Background(), nil, 7, bad); !errors.Is(err, ErrComposeDraftInput) {
			t.Fatal("invalid operation reached the database")
		}
	}
	if PublicError(ErrComposeDraftChanged) != ErrComposeDraftChanged.Error() || strings.Contains(PublicError(errors.New("Private content")), "Private content") {
		t.Fatal("unsafe public error")
	}
}

func TestAmandaComposeDraftCipher(t *testing.T) {
	synthetic(t)
	d := AmandaComposeDraftData{Channel: "single", Version: 2, UpdatedAt: 123, BodyMode: "html", Subject: "Private subject", Body: "<p>Private response</p>\r\n\t", Name: "Private name", TemplateID: 33, IncludeLogo: true}
	content, err := d.seal(7)
	second, err2 := d.seal(7)
	if err != nil || err2 != nil || content == second || strings.Contains(content, "Private") {
		t.Fatal("draft not uniquely sealed")
	}
	shell := AmandaComposeDraftData{Channel: d.Channel, Version: d.Version, UpdatedAt: d.UpdatedAt}
	out := shell
	if out.open(7, content) != nil || out != d {
		t.Fatal("draft ciphertext failed to round-trip exactly")
	}
	for _, changed := range []AmandaComposeDraftData{
		{Channel: "amanda", Version: 2, UpdatedAt: 123}, {Channel: "single", Version: 3, UpdatedAt: 123}, {Channel: "single", Version: 2, UpdatedAt: 124},
	} {
		if changed.open(7, content) == nil {
			t.Fatal("ciphertext unbound from channel, revision or timestamp")
		}
	}
	if shell.open(9, content) == nil || shell.open(7, content[:len(content)-6]) == nil {
		t.Fatal("damaged or cross-owner draft accepted")
	}
	t.Setenv(outreachsmtp.KeyEnv, "")
	if _, err := d.seal(7); err == nil || shell.open(7, content) == nil {
		t.Fatal("draft storage still usable without key")
	}
}

func TestAmandaComposeDraftPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	const table = "okwhip_amanda_compose_drafts"
	t.Setenv("BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE", "")
	get := func(channel string) AmandaComposeDraftInput {
		return AmandaComposeDraftInput{Action: "get", Channel: channel}
	}
	initial, first, future := int64(0), int64(1), int64(8)
	single := AmandaComposeDraftInput{Action: "save", Channel: "single", Version: &initial, BodyMode: "html", Subject: "Private subject", Body: "<p>Private body</p>\r\n\t", Name: "Private name", TemplateID: 37, IncludeLogo: true}
	amanda := AmandaComposeDraftInput{Action: "save", Channel: "amanda", Version: &initial, BodyMode: "plain", Body: strings.Repeat("字", 32000)}
	for _, in := range []AmandaComposeDraftInput{single, amanda, get("single"), get("amanda")} {
		if _, err := AmandaComposeDraft(ctx, db, actor, in); err == nil {
			t.Fatal("disabled owner channel accessed drafts")
		}
	}
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	for _, in := range []AmandaComposeDraftInput{single, amanda, get("single"), get("amanda")} {
		if _, err := AmandaComposeDraft(ctx, db, actor+1, in); err == nil {
			t.Fatal("non-owner accessed drafts")
		}
	}
	for channel, mode := range map[string]string{"single": "template", "amanda": "plain"} {
		d, err := AmandaComposeDraft(ctx, db, actor, get(channel))
		if err != nil || d != (AmandaComposeDraftData{Channel: channel, BodyMode: mode}) {
			t.Fatalf("wrong empty state: %v", err)
		}
	}
	missing := single
	missing.Version = &future
	if _, err := AmandaComposeDraft(ctx, db, actor, missing); !errors.Is(err, ErrComposeDraftChanged) {
		t.Fatal("future revision created a draft")
	}
	count(table, 0)
	stored := map[string]AmandaComposeDraftData{}
	for _, in := range []AmandaComposeDraftInput{single, amanda} {
		saved, err := AmandaComposeDraft(ctx, db, actor, in)
		if err != nil || saved.Version != 1 || saved.UpdatedAt <= 0 || saved.Body != in.Body || saved.Subject != in.Subject || saved.Name != in.Name || saved.TemplateID != in.TemplateID || saved.IncludeLogo != in.IncludeLogo {
			t.Fatalf("initial draft failed: %v", err)
		}
		stored[in.Channel] = saved
		if _, err := AmandaComposeDraft(ctx, db, actor, in); !errors.Is(err, ErrComposeDraftChanged) {
			t.Fatal("stale first write was accepted")
		}
	}
	// Reapplying the additive schema must retain both encrypted payloads.
	for _, q := range mailhealth.SchemaStatements() {
		exec(q)
	}
	count(table, 2)
	count(table+" WHERE content LIKE '%Private%' OR content LIKE '%字%'", 0)
	for channel, saved := range stored {
		if got, err := AmandaComposeDraft(ctx, db, actor, get(channel)); err != nil || got != saved {
			t.Fatalf("separate channel did not round-trip: %v", err)
		}
	}
	clearDraft := AmandaComposeDraftInput{Action: "save", Channel: "single", Version: &first, BodyMode: "template"}
	empty, err := AmandaComposeDraft(ctx, db, actor, clearDraft)
	if err != nil || empty.Version != 2 || empty.Body != "" || empty.Subject != "" || empty.Name != "" || empty.TemplateID != 0 || empty.IncludeLogo {
		t.Fatal("clearing draft lost revision or retained content")
	}
	single.Version = &first
	if _, err := AmandaComposeDraft(ctx, db, actor, single); !errors.Is(err, ErrComposeDraftChanged) {
		t.Fatal("stale editor overwrote a deliberately cleared draft")
	}
	if got, err := AmandaComposeDraft(ctx, db, actor, get("single")); err != nil || got != empty {
		t.Fatal("version conflict changed the saved draft")
	}
	// Two tabs submit from the same prior version. Exactly one save can win.
	type result struct {
		draft AmandaComposeDraftData
		err   error
	}
	results := make(chan result, 2)
	for _, text := range []string{"first edit", "second edit"} {
		next := amanda
		next.Version = &first
		next.Body = text
		go func(in AmandaComposeDraftInput) {
			d, err := AmandaComposeDraft(ctx, db, actor, in)
			results <- result{d, err}
		}(next)
	}
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || a.draft.Version != 2 || !errors.Is(b.err, ErrComposeDraftChanged) {
		t.Fatalf("concurrent compare-and-save failed: %v / %v", a.err, b.err)
	}
	if got, err := AmandaComposeDraft(ctx, db, actor, get("amanda")); err != nil || got != a.draft {
		t.Fatal("persisted draft differs from concurrent winner")
	}
	exec("UPDATE " + table + " SET updated_at=updated_at+1 WHERE channel='amanda'")
	if got, err := AmandaComposeDraft(ctx, db, actor, get("amanda")); !errors.Is(err, ErrUnavailable) || got != (AmandaComposeDraftData{}) {
		t.Fatal("tampered metadata returned content")
	}
	for _, name := range []string{"okwhip_outreach_deliveries", "okwhip_amanda_messages", "okwhip_amanda_limits", "okwhip_amanda_preferences", "okwhip_amanda_preset_queue", "okwhip_amanda_group_members"} {
		count(name, 0)
	}
}
