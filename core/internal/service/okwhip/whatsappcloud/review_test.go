package whatsappcloud

// Okwhip modification, 2026-12-01: boundaries from the PR #48 review —
// statuses that arrive before Send records the Meta id, BSUID-only senders,
// and send outcomes that cannot be proven unaccepted. Synthetic fixtures only.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func statusDelivery(id, state, recipient, bsuid string, code int) []byte {
	status := map[string]any{"id": id, "status": state, "timestamp": strconv.FormatInt(time.Now().Unix(), 10)}
	if recipient != "" {
		status["recipient_id"] = recipient
	}
	if bsuid != "" {
		status["recipient_user_id"] = bsuid
	}
	if code > 0 {
		status["errors"] = []map[string]any{{"code": code}}
	}
	return delivery(wabaID, phoneID, nil, []map[string]any{status})
}

func TestEarlyStatusesAreReconciledWhenSendRecordsTheMessageID(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f.receive(delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInboundEarly1", customer, time.Now().Unix()}}, nil))
	// Meta pushes delivered (and a stale sent) before the HTTP response returns.
	f.reply = func(w http.ResponseWriter) {
		first := statusDelivery("wamid.SyntheticOutbound0001", "delivered", customer, "", 0)
		_, err := Receive(ctx, f.db, first, sign(first))
		if err == nil {
			raw := statusDelivery("wamid.SyntheticOutbound0001", "sent", customer, "", 0)
			_, err = Receive(ctx, f.db, raw, sign(raw))
		}
		if err != nil {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write([]byte(`{"messaging_product":"whatsapp","messages":[{"id":"wamid.SyntheticOutbound0001"}]}`))
	}
	record, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-early-status"))
	if err != nil || record.Status != "delivered" || record.MessageID != "wamid.SyntheticOutbound0001" {
		t.Fatalf("early delivered not applied at send: %+v %v", record, err)
	}
	// A duplicate of an older status never downgrades.
	if s := f.receive(statusDelivery("wamid.SyntheticOutbound0001", "sent", customer, "", 0)); s.Duplicate != 1 {
		t.Fatalf("duplicate status: %+v", s)
	}
	if got := outboundStatus(t, f, record.ID); got != "delivered" {
		t.Fatalf("status regressed: %s", got)
	}
	// A later read (BSUID-only status, phone omitted) still advances by our own message id.
	f.receive(statusDelivery("wamid.SyntheticOutbound0001", "read", "", "US.13491208655302741918", 0))
	if got := outboundStatus(t, f, record.ID); got != "read" {
		t.Fatalf("BSUID-only read not applied: %s", got)
	}
	// A status for another phone recipient is stored but never applied.
	f.receive(statusDelivery("wamid.SyntheticOutbound0001", "failed", "15550001111", "", 131026))
	if got := outboundStatus(t, f, record.ID); got != "read" {
		t.Fatalf("other recipient's failed applied: %s", got)
	}
}

func TestEarlyFailedStatusIsTerminalAtSend(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f.receive(delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInboundEarly2", customer, time.Now().Unix()}}, nil))
	raw := statusDelivery("wamid.SyntheticOutbound0001", "failed", customer, "", 131049)
	f.receive(raw) // stored before Send knows the id: no outbound matches yet
	record, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-early-failed"))
	if err != nil || record.Status != "failed" || record.ErrorCode != "131049" {
		t.Fatalf("early failed not applied: %+v %v", record, err)
	}
	f.receive(statusDelivery("wamid.SyntheticOutbound0001", "read", customer, "", 0))
	if got := outboundStatus(t, f, record.ID); got != "failed" {
		t.Fatalf("failed is terminal: %s", got)
	}
}

func TestBSUIDOnlyInboundIsStoredUnlinkedAndCannotOpenPhoneWindow(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	identities := f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_identities`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	items := []map[string]any{
		{"id": "wamid.SyntheticBsuidOnly01", "from_user_id": "US.13491208655302741918", "timestamp": ts, "type": "text", "text": map[string]any{"body": "hi"}},
		{"id": "wamid.SyntheticBsuidParent1", "from_user_id": "US.ENT.11815799212886844830", "timestamp": ts, "type": "text", "text": map[string]any{"body": "hi"}},
		{"id": "wamid.SyntheticBothIds0001", "from": customer, "from_user_id": "US.99999999999999999999", "timestamp": ts, "type": "text", "text": map[string]any{"body": "hi"}},
		{"id": "wamid.SyntheticNoSender001", "timestamp": ts, "type": "text", "text": map[string]any{"body": "hi"}},
		{"id": "wamid.SyntheticBadBsuid001", "from_user_id": "us.lower-case!", "timestamp": ts, "type": "text", "text": map[string]any{"body": "hi"}},
	}
	value := map[string]any{"messaging_product": "whatsapp", "metadata": map[string]any{"phone_number_id": phoneID}, "messages": items}
	raw, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []map[string]any{{"id": wabaID, "changes": []map[string]any{{"field": "messages", "value": value}}}}})
	if s := f.receive(raw); s.Messages != 3 || s.Ignored != 2 {
		t.Fatalf("BSUID delivery: %+v", s)
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound WHERE wa_id='' AND user_id='US.13491208655302741918' AND identity_id IS NULL`) != 1 {
		t.Fatal("BSUID-only message not stored unlinked")
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound WHERE wa_id=? AND identity_id=?`, customer, f.identity.ID) != 1 {
		t.Fatal("phone+BSUID message must still link by exact phone")
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != identities {
		t.Fatal("a BSUID created an identity")
	}
	page, err := Inbox(context.Background(), f.db, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.List {
		if item.WaID == "" && (item.WindowOpen || item.UserID == "") {
			t.Fatalf("BSUID-only row: %+v", item)
		}
	}
	// A BSUID-only inbound never opens the phone window for sending.
	f2 := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	only := map[string]any{"messaging_product": "whatsapp", "metadata": map[string]any{"phone_number_id": phoneID}, "messages": items[:1]}
	raw, _ = json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []map[string]any{{"id": wabaID, "changes": []map[string]any{{"field": "messages", "value": only}}}}})
	f2.receive(raw)
	if _, err := Send(context.Background(), f2.db, f2.store, SendInput{IdentityID: f2.identity.ID, DraftID: f2.draft, Confirm: true}, owner("send-bsuid-window")); !errors.Is(err, ErrWindowClosed) || f2.sent() != 0 {
		t.Fatalf("BSUID-only inbound opened the phone window: %v", err)
	}
}

func TestUnprovableSendOutcomesAreUnknownNotFailed(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter){
		"eof after full request": func(w http.ResponseWriter) {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
		},
		"server error":       func(w http.ResponseWriter) { w.WriteHeader(502) },
		"timeout status":     func(w http.ResponseWriter) { w.WriteHeader(408) },
		"success without id": func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"messaging_product":"whatsapp"}`)) },
		"success unreadable": func(w http.ResponseWriter) { _, _ = w.Write([]byte(`not json`)) },
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if _, err := SaveSettings(fullSettings()); err != nil {
				t.Fatal(err)
			}
			f.receive(delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInboundUnk01", customer, time.Now().Unix()}}, nil))
			f.reply = reply
			ctx := context.Background()
			record, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-unknown"))
			if !errors.Is(err, ErrSendUncertain) || errors.Is(err, ErrSendFailed) || record.Status != "unknown" {
				t.Fatalf("outcome: %+v %v", record, err)
			}
			again, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-unknown"))
			if err != nil || again.Status != "unknown" || f.sent() != 1 {
				t.Fatalf("same key must replay without a second request: %+v %v sent=%d", again, err, f.sent())
			}
		})
	}
}
