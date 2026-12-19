package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func TestAmandaPreferenceValidation(t *testing.T) {
	p := AmandaPreferenceData{Mode: "preset", Selected: 9, Instruction: strings.Repeat("字", 1000)}
	for i := 0; i < 10; i++ {
		p.Presets = append(p.Presets, AmandaPreset{fmt.Sprintf("%s%d", strings.Repeat("展", 29), i), strings.Repeat("信", 2000)})
	}
	if !p.normalize() {
		t.Fatal("character limits treated as byte limits")
	}
	for _, bad := range []AmandaPreferenceData{
		{}, {Mode: "auto"}, {Mode: "preset"}, {Mode: "manual", Selected: 1}, {Mode: "ai", Selected: -1},
		{Mode: "ai", Instruction: strings.Repeat("字", 1001)}, {Mode: "ai", Instruction: "test\x00"},
		{Mode: "manual", Presets: append(p.Presets, AmandaPreset{"last", "test"})},
		{Mode: "preset", Presets: []AmandaPreset{{"Hello", "ok"}, {" hello ", "other"}}},
		{Mode: "preset", Presets: []AmandaPreset{{"A", "ok"}}, Selected: 1},
	} {
		if bad.normalize() {
			t.Fatal("invalid mode, template set or instruction accepted")
		}
	}
	for _, item := range []AmandaPreset{{"  ", "test"}, {"a\nb", "ok"}, {"A", " \n "}, {"x", "x\ry"}, {"x", "\xff"}, {strings.Repeat("名", 31), "ok"}, {"A", strings.Repeat("文", 2001)}} {
		bad := AmandaPreferenceData{Mode: "preset", Presets: []AmandaPreset{item}}
		if bad.normalize() {
			t.Fatal("invalid preset accepted")
		}
	}
	for _, bad := range []AmandaPreferenceInput{{}, {Action: "get", Confirmed: true}, {Action: "save", Mode: "manual"}, {Action: "save", Mode: "ai", Version: -1, Confirmed: true}} {
		if _, err := AmandaPreferences(context.Background(), nil, 7, bad); !errors.Is(err, ErrPreferenceInput) {
			t.Fatal("invalid action accepted")
		}
	}
}

func TestAmandaPreferenceBinding(t *testing.T) {
	synthetic(t)
	p := AmandaPreferenceData{Version: 1, Mode: "preset", Presets: []AmandaPreset{{"Contact", "Private reply"}}, Instruction: "Private instruction", Since: 100, ThroughID: 10}
	content, err := p.seal(7)
	if err != nil || strings.Contains(content, "Private reply") {
		t.Fatal("settings not sealed")
	}
	blank := AmandaPreferenceData{Version: 1, Since: 100, ThroughID: 10}
	out := blank
	if out.open(7, content) != nil || !reflect.DeepEqual(out, p) {
		t.Fatal("settings did not round-trip")
	}
	raw, err := json.Marshal(out)
	var public map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &public) != nil || len(public) != 5 || public["mode"] == nil || public["presets"] == nil || public["version"] == nil || public["selected"] == nil || public["instruction"] == nil {
		t.Fatal("internal activation boundary leaked to browser")
	}
	for _, bad := range []AmandaPreferenceData{{Version: 2, Since: 100, ThroughID: 10}, {Version: 1, Since: 101, ThroughID: 10}, {Version: 1, Since: 100, ThroughID: 11}} {
		if bad.open(7, content) == nil {
			t.Fatal("changed activation boundary accepted")
		}
	}
	if blank.open(8, content) == nil || blank.open(7, content[:len(content)-5]) == nil {
		t.Fatal("wrong owner or damaged ciphertext accepted")
	}
}

func TestAmandaPreferencesPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	t.Setenv("BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE", "")
	ctx := context.Background()
	const actor int64 = 7
	get := AmandaPreferenceInput{Action: "get"}
	in := AmandaPreferenceInput{Action: "save", Mode: "preset", Confirmed: true, Presets: []AmandaPreset{{" Sales ", " Thanks\r\nAmanda "}, {"Ask", "Private response"}}, Instruction: "Private tone", Selected: 1}
	for _, v := range []AmandaPreferenceInput{get, in} {
		if _, err := AmandaPreferences(ctx, db, actor+1, v); err == nil {
			t.Fatal("non-owner accessed preferences")
		}
	}
	if p, err := AmandaPreferences(ctx, db, actor, get); err != nil || p.Version != 0 || p.Mode != "manual" || p.Presets == nil || len(p.Presets) > 0 {
		t.Fatalf("wrong default: %v", err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "false")
	if _, err := AmandaPreferences(ctx, db, actor, in); !errors.Is(err, ErrPreferenceUnavailable) {
		t.Fatalf("preset without sync: %v", err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "true")
	if !amandaAIEnabled() {
		ai := in
		ai.Mode = "ai"
		if _, err := AmandaPreferences(ctx, db, actor, ai); !errors.Is(err, ErrPreferenceUnavailable) {
			t.Fatalf("missing model: %v", err)
		}
	}
	future := in
	future.Version = 3
	if _, err := AmandaPreferences(ctx, db, actor, future); !errors.Is(err, ErrPreferenceChanged) {
		t.Fatalf("stale initialization: %v", err)
	}
	count("okwhip_amanda_preferences", 0)
	const ref = "ws-00000000000000000000000000000003"
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES(?,'buyer@vendor.invalid','vendor.invalid',?,1,1,'accepted',1,'{}',7)`, ref, outreachsmtp.AmandaEmail)
	exec(`INSERT INTO okwhip_amanda_messages(id,actor,thread_ref,delivery_ref,direction,event_key,stamp,content)
 VALUES(41,7,?,?,'in','in:old',1,'fixture'),(42,8,?,?,'in','in:other',1,'fixture')`, ref, ref, ref, ref)
	status := func() string {
		t.Helper()
		st, err := AmandaInbox(ctx, db, actor, AmandaInboxInput{Action: "status"})
		if err != nil || st.Unread != 1 {
			t.Fatalf("settings changed unread: %v", err)
		}
		return st.Revision
	}
	before := status()
	now := time.Now().Unix()
	p, err := AmandaPreferences(ctx, db, actor, in)
	if err != nil || p.Version != 1 || p.Mode != "preset" || p.Selected != 1 || p.Since < now || p.ThroughID != 41 || len(p.Presets) != 2 || p.Presets[0] != (AmandaPreset{"Sales", "Thanks\nAmanda"}) {
		t.Fatalf("failed initial save: %v", err)
	}
	if status() == before {
		t.Fatal("inbox revision ignored preference changes")
	}
	count("okwhip_amanda_preferences WHERE content LIKE '%Private response%'", 0)
	if _, err := AmandaPreferences(ctx, db, actor, in); !errors.Is(err, ErrPreferenceChanged) {
		t.Fatal("duplicate creation")
	}
	got, err := AmandaPreferences(ctx, db, actor, get)
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("loaded preference mismatch: %v", err)
	}
	exec(`INSERT INTO okwhip_amanda_messages(id,actor,thread_ref,delivery_ref,direction,event_key,stamp,content)
 VALUES(43,7,?,?,'out','out:more',1,'fixture')`, ref, ref)
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "false")
	stop := AmandaPreferenceInput{Action: "save", Version: 1, Confirmed: true, Mode: "manual"}
	if p, err = AmandaPreferences(ctx, db, actor, stop); err != nil || p.Mode != "manual" || p.Version != 2 || p.ThroughID != 43 {
		t.Fatalf("failed to disable while sync unavailable: %v", err)
	}
	if _, err = AmandaPreferences(ctx, db, actor, stop); !errors.Is(err, ErrPreferenceChanged) {
		t.Fatal("stale update")
	}
	exec("UPDATE okwhip_amanda_preferences SET through_id=0")
	if _, err = AmandaPreferences(ctx, db, actor, get); err == nil {
		t.Fatal("tampered activation boundary accepted")
	}
	count("okwhip_outreach_deliveries", 1)
	count("okwhip_amanda_messages", 3)
}
