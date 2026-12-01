package whatsappcloud

// Synthetic fixtures only: an isolated PostgreSQL schema, generated secrets
// and a local TLS server standing in for the Graph API. This is not a real
// Meta acceptance and nothing reaches WhatsApp.

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	phoneID   = "109876543210987"
	wabaID    = "209876543210987"
	appSecret = "0123456789abcdef0123456789abcdef"
	token     = "EAASyntheticAccessToken0123456789abcdefghij"
	customer  = "15551234567"
)

type fixture struct {
	t        *testing.T
	db       gdb.DB
	node     gdb.ConfigNode
	store    *whatsapp.Store
	identity whatsapp.Identity
	draft    int64
	path     string
	graph    *httptest.Server
	mu       sync.Mutex
	requests []capturedRequest
	reply    func(w http.ResponseWriter)
}

type capturedRequest struct {
	Path, Auth, ContentType string
	Body                    map[string]any
}

func isolate(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "supplier")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := settingsPath
	path := filepath.Join(dir, ".okwhip-whatsapp-cloud.json")
	settingsPath = func() string { return path }
	t.Cleanup(func() { settingsPath = old })
	t.Setenv("BILLIONMAIL_AI_MASTER_KEY_FILE", filepath.Join(dir, ".ai-master-key"))
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://console.example.org")
	return path
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("W1_TEST_POSTGRES") != "true" {
		t.Skip("set W1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	for _, name := range []string{"W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+name+"_ENABLED", "true")
	}
	f := &fixture{t: t, path: isolate(t)}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("wa_cloud_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	f.node = node
	if f.db, err = gdb.New(node); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	f.exec(`CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	f.exec(`INSERT INTO bm_contact_groups VALUES(1,'Synthetic')`)
	f.exec(`CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,active INT,status INT,create_time BIGINT,UNIQUE(group_id,email))`)
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range append(append(append(suppression.SchemaStatements(), sourcing.SchemaStatements()...), whatsapp.SchemaStatements()...), SchemaStatements()...) {
			f.exec(statement)
		}
	}
	data := sourcing.NewStore(f.db)
	strategy, err := data.CreateStrategy(ctx, "Synthetic foodservice", sourcing.StrategyConfig{GroupID: 1, AllowedSources: []string{"manual"}, MaxCompanies: 100, MaxQueries: 10, MaxPages: 10, ReviewMode: "owner", Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}, owner("strategy-create"))
	if err != nil {
		t.Fatal(err)
	}
	company, err := data.CreateCompany(ctx, strategy.ID, strategy.Version, sourcing.CompanyInput{Name: "Synthetic Bakery", Domain: "synthetic.example.invalid", EntityRole: "buyer", CompanyType: "bakery"}, owner("company-create"))
	if err != nil {
		t.Fatal(err)
	}
	f.store = whatsapp.NewStore(f.db)
	created, err := f.store.CreateIdentity(ctx, whatsapp.IdentityInput{CompanyID: company.Company.ID, AccountRef: "synthetic-account", UserID: "synthetic-user", Phone: "+" + customer, DisplayName: "Synthetic contact"}, owner("identity-create"))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := f.store.SaveDraft(ctx, created.Identity.ID, created.Identity.Version, whatsapp.DraftInput{Kind: "text", Text: "Synthetic service reply", Language: "en"}, owner("draft-create"))
	if err != nil {
		t.Fatal(err)
	}
	f.identity, f.draft = saved.Identity, saved.RelatedID

	f.reply = func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"messaging_product":"whatsapp","contacts":[{"input":"` + customer + `","wa_id":"` + customer + `"}],"messages":[{"id":"wamid.SyntheticOutbound0001"}]}`))
	}
	f.graph = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.requests = append(f.requests, capturedRequest{Path: r.Method + " " + r.URL.RequestURI(), Auth: r.Header.Get("Authorization"), ContentType: r.Header.Get("Content-Type"), Body: body})
		reply := f.reply
		f.mu.Unlock()
		reply(w)
	}))
	t.Cleanup(f.graph.Close)
	oldBase, oldClient := graphBase, newHTTPClient
	graphBase = f.graph.URL
	newHTTPClient = func() (*http.Client, error) { return f.graph.Client(), nil }
	t.Cleanup(func() { graphBase, newHTTPClient = oldBase, oldClient })
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	n, err := f.db.GetCount(context.Background(), sql, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) sent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func owner(key string) sourcing.Actor {
	return sourcing.Actor{ID: 1, Label: "ui:synthetic-owner", Source: "ui", Owner: true, IdempotencyKey: key}
}

func fullSettings() SettingsInput {
	return SettingsInput{Enabled: true, SendEnabled: true, PhoneNumberID: phoneID, WABAID: wabaID, AccessToken: token, AppSecret: appSecret}
}

func sign(raw []byte) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(raw)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

type msg struct {
	id, from string
	ts       int64
}

func delivery(waba, phone string, messages []msg, statuses []map[string]any) []byte {
	list := []map[string]any{}
	for _, m := range messages {
		list = append(list, map[string]any{"id": m.id, "from": m.from, "timestamp": strconv.FormatInt(m.ts, 10), "type": "text", "text": map[string]any{"body": "Synthetic inbound " + m.id}})
	}
	value := map[string]any{"messaging_product": "whatsapp", "metadata": map[string]any{"display_phone_number": "15550000000", "phone_number_id": phone}, "messages": list}
	if statuses != nil {
		value["statuses"] = statuses
	}
	raw, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []map[string]any{{"id": waba, "changes": []map[string]any{{"field": "messages", "value": value}}}}})
	return raw
}

func (f *fixture) receive(raw []byte) Summary {
	f.t.Helper()
	summary, err := Receive(context.Background(), f.db, raw, sign(raw))
	if err != nil {
		f.t.Fatal(err)
	}
	return summary
}

func TestUnconfiguredReceivesAndSendsNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	view, err := GetSettings()
	if err != nil || view.ReceiveReady || view.SendReady || view.Enabled || view.GraphVersion != "v26.0" || view.WebhookURL != "https://console.example.org"+WebhookPath {
		t.Fatalf("fresh settings: %+v %v", view, err)
	}
	if _, err := Verify("subscribe", "anything", "123"); !errors.Is(err, ErrDisabled) {
		t.Fatal("verification answered while unconfigured")
	}
	raw := delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInbound0001", customer, time.Now().Unix()}}, nil)
	if _, err := Receive(ctx, f.db, raw, sign(raw)); !errors.Is(err, ErrDisabled) {
		t.Fatal("delivery accepted while unconfigured")
	}
	if _, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-unconfigured")); !errors.Is(err, ErrDisabled) {
		t.Fatalf("send while unconfigured: %v", err)
	}
	// Receiving on, sending off: still nothing goes out.
	in := fullSettings()
	in.SendEnabled, in.AccessToken = false, ""
	if _, err := SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	f.receive(raw)
	if _, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}, owner("send-switch-off")); !errors.Is(err, ErrDisabled) {
		t.Fatalf("send with the send switch off: %v", err)
	}
	if f.sent() != 0 || f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_outbound`) != 0 {
		t.Fatal("a request or attempt was recorded while sending was off")
	}
}

func TestSettingsSecretsAreWriteOnly(t *testing.T) {
	path := isolate(t)
	if _, err := SaveSettings(SettingsInput{Enabled: true, PhoneNumberID: phoneID}); err == nil {
		t.Fatal("enabled without WABA and app secret")
	}
	if _, err := SaveSettings(SettingsInput{Enabled: true, SendEnabled: true, PhoneNumberID: phoneID, WABAID: wabaID, AppSecret: appSecret}); err == nil {
		t.Fatal("send enabled without an access token")
	}
	for name, in := range map[string]SettingsInput{
		"phone":  {PhoneNumberID: "12ab"},
		"waba":   {WABAID: "1"},
		"token":  {AccessToken: "short"},
		"secret": {AppSecret: "has space in it 000"},
	} {
		if _, err := SaveSettings(in); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	view, err := SaveSettings(fullSettings())
	if err != nil || !view.ReceiveReady || !view.SendReady || len(view.VerifyToken) != 48 {
		t.Fatalf("full save: %+v %v", view, err)
	}
	verify := view.VerifyToken
	raw, _ := os.ReadFile(path)
	again, _ := GetSettings()
	readJSON, _ := json.Marshal(again)
	for _, secret := range []string{token, appSecret, verify} {
		if strings.Contains(string(raw), secret) || strings.Contains(string(readJSON), secret) {
			t.Fatal("secret stored or returned in plaintext")
		}
	}
	if again.VerifyToken != "" || !again.HasAccessToken || !again.HasAppSecret || !again.HasVerifyToken {
		t.Fatalf("read view: %+v", again)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal("settings file mode")
	}
	keep := fullSettings()
	keep.AccessToken, keep.AppSecret = "", ""
	if view, err := SaveSettings(keep); err != nil || !view.SendReady || view.VerifyToken != "" {
		t.Fatalf("empty secret fields must keep stored values and verify token: %+v %v", view, err)
	}
	if got, err := Verify("subscribe", verify, "1158201444"); err != nil || got != "1158201444" {
		t.Fatal("verification with the generated token")
	}
	for _, c := range [][3]string{{"unsubscribe", verify, "1"}, {"subscribe", verify[:47] + "x", "1"}, {"subscribe", verify, "<script>"}, {"subscribe", "", "1"}} {
		if _, err := Verify(c[0], c[1], c[2]); !errors.Is(err, ErrSignature) {
			t.Fatalf("verification accepted %v", c)
		}
	}
	moved := keep
	moved.WABAID = "309876543210987"
	if _, err := SaveSettings(moved); err == nil {
		t.Fatal("a token kept sending for another business account")
	}
	moved.SendEnabled = false
	if view, err := SaveSettings(moved); err != nil || view.HasAccessToken {
		t.Fatal("changing the business account must drop the old token")
	}
	regen := moved
	regen.RegenerateVerifyToken = true
	if view, err := SaveSettings(regen); err != nil || view.VerifyToken == "" || view.VerifyToken == verify {
		t.Fatal("verify token not regenerated")
	}
	if _, err := Verify("subscribe", verify, "1"); err == nil {
		t.Fatal("old verify token still accepted")
	}
	_ = os.Chmod(path, 0o644)
	if _, err := GetSettings(); !errors.Is(err, ErrStorage) {
		t.Fatal("loose settings file accepted")
	}
	if _, err := receiveConfig(); err == nil {
		t.Fatal("receiving from an untrusted settings file")
	}
}

func TestWebhookVerifiesSignatureBeforeParsingAndBoundsInput(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	garbage := []byte(`{not json`)
	if _, err := Receive(ctx, f.db, garbage, "sha256="+strings.Repeat("0", 64)); !errors.Is(err, ErrSignature) {
		t.Fatalf("unsigned garbage reached the parser: %v", err)
	}
	if _, err := Receive(ctx, f.db, garbage, sign(garbage)); !errors.Is(err, ErrPayload) {
		t.Fatalf("signed garbage: %v", err)
	}
	good := delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInbound0001", customer, time.Now().Unix()}}, nil)
	for name, header := range map[string]string{"missing": "", "sha1": "sha1=" + strings.Repeat("0", 40), "other secret": func() string {
		mac := hmac.New(sha256.New, []byte("another-secret-value-000000000000"))
		mac.Write(good)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}(), "tampered": sign(append([]byte(" "), good...))} {
		if _, err := Receive(ctx, f.db, good, header); !errors.Is(err, ErrSignature) {
			t.Fatalf("%s signature accepted", name)
		}
	}
	big := make([]byte, MaxBody+1)
	if _, err := Receive(ctx, f.db, big, sign(big)); !errors.Is(err, ErrTooLarge) {
		t.Fatal("oversized body accepted")
	}
	many := make([]msg, maxItems+1)
	for i := range many {
		many[i] = msg{fmt.Sprintf("wamid.SyntheticBulk%06d", i), customer, time.Now().Unix()}
	}
	raw := delivery(wabaID, phoneID, many, nil)
	if _, err := Receive(ctx, f.db, raw, sign(raw)); !errors.Is(err, ErrPayload) {
		t.Fatal("more than the item bound accepted")
	}
	wrongObject := []byte(strings.Replace(string(good), "whatsapp_business_account", "page", 1))
	if _, err := Receive(ctx, f.db, wrongObject, sign(wrongObject)); !errors.Is(err, ErrPayload) {
		t.Fatal("non-WhatsApp object accepted")
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound`) != 0 {
		t.Fatal("refused deliveries stored rows")
	}
}

func TestWebhookBoundariesDedupAndUnknownNumbers(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	identities := f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_identities`)
	ts := time.Now().Add(-time.Minute).Unix()
	raw := delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInbound0001", customer, ts}, {"wamid.SyntheticStranger01", "15559990000", ts}, {"wamid.SyntheticFuture0001", customer, time.Now().Add(time.Hour).Unix()}}, nil)
	if s := f.receive(raw); s.Messages != 2 || s.Ignored != 1 {
		t.Fatalf("first delivery: %+v", s)
	}
	if s := f.receive(raw); s.Messages != 0 || s.Duplicate != 2 {
		t.Fatalf("Meta retry not deduplicated: %+v", s)
	}
	for _, other := range [][2]string{{"309876543210987", phoneID}, {wabaID, "119876543210987"}} {
		raw := delivery(other[0], other[1], []msg{{"wamid.SyntheticOtherBoundary", customer, ts}}, nil)
		if s := f.receive(raw); s.Messages != 0 || s.Ignored != 1 {
			t.Fatalf("delivery for another WABA/phone stored: %+v", s)
		}
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound WHERE wa_id=? AND identity_id=?`, customer, f.identity.ID) != 1 {
		t.Fatal("known number not linked to its identity")
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound WHERE wa_id='15559990000' AND identity_id IS NULL`) != 1 {
		t.Fatal("unknown number not stored unlinked")
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != identities || f.count(`SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 1 {
		t.Fatal("an inbound message created an identity or a company")
	}
	page, err := Inbox(context.Background(), f.db, 10, 0)
	if err != nil || page.Total != 2 || !page.List[0].WindowOpen {
		t.Fatalf("inbox: %+v %v", page, err)
	}
}

func TestManualSendRequiresWindowPolicyAndIsIdempotent(t *testing.T) {
	f := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	in := SendInput{IdentityID: f.identity.ID, DraftID: f.draft, Confirm: true}
	if _, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: f.draft}, owner("send-no-confirm")); !errors.Is(err, ErrConfirm) {
		t.Fatal("send without explicit confirmation")
	}
	if _, err := Send(ctx, f.db, f.store, in, owner("send-no-window")); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("send without an inbound: %v", err)
	}
	old := delivery(wabaID, phoneID, []msg{{"wamid.SyntheticOld000001", customer, time.Now().Add(-25 * time.Hour).Unix()}}, nil)
	f.receive(old)
	if _, err := Send(ctx, f.db, f.store, in, owner("send-old-window")); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("send after the window closed: %v", err)
	}
	// An inbound from the same number on another business number never opens it.
	f.exec(`INSERT INTO okwhip_whatsapp_cloud_inbound(waba_id,phone_number_id,message_id,wa_id,type,meta_timestamp,received_at) VALUES ('309876543210987',?,'wamid.SyntheticElsewhere1',?,'text',?,?)`, phoneID, customer, time.Now().Unix(), time.Now().Unix())
	if _, err := Send(ctx, f.db, f.store, in, owner("send-other-boundary")); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("window opened by another boundary: %v", err)
	}
	if f.sent() != 0 {
		t.Fatal("a request left while the window was closed")
	}
	f.receive(delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInbound0002", customer, time.Now().Add(-time.Hour).Unix()}}, nil))
	record, err := Send(ctx, f.db, f.store, in, owner("send-ok-0001"))
	if err != nil || record.Status != "accepted" || record.MessageID != "wamid.SyntheticOutbound0001" || record.WaID != customer {
		t.Fatalf("send: %+v %v", record, err)
	}
	f.mu.Lock()
	request := f.requests[0]
	f.mu.Unlock()
	want := map[string]any{"messaging_product": "whatsapp", "recipient_type": "individual", "to": customer, "type": "text", "text": map[string]any{"preview_url": false, "body": "Synthetic service reply"}}
	if request.Path != "POST /v26.0/"+phoneID+"/messages" || request.Auth != "Bearer "+token || request.ContentType != "application/json" || mustJSON(request.Body) != mustJSON(want) {
		t.Fatalf("request is not the single text body the broker allows: %+v", request)
	}
	if again, err := Send(ctx, f.db, f.store, in, owner("send-ok-0001")); err != nil || again.ID != record.ID || f.sent() != 1 {
		t.Fatal("idempotent replay sent again")
	}
	other, _ := f.store.SaveDraft(ctx, f.identity.ID, currentVersion(t, f), whatsapp.DraftInput{Kind: "text", Text: "Another synthetic reply", Language: "en"}, owner("draft-create-2"))
	if _, err := Send(ctx, f.db, f.store, SendInput{IdentityID: f.identity.ID, DraftID: other.RelatedID, Confirm: true}, owner("send-ok-0001")); !errors.Is(err, ErrConflict) {
		t.Fatalf("same key with another draft: %v", err)
	}
	if f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_outbound WHERE text LIKE ?`, "%"+token+"%") != 0 {
		t.Fatal("token stored")
	}

	// Statuses advance only forward, only for the recipient we sent to.
	status := func(id, state, recipient string) []byte {
		return delivery(wabaID, phoneID, nil, []map[string]any{{"id": id, "status": state, "timestamp": strconv.FormatInt(time.Now().Unix(), 10), "recipient_id": recipient}})
	}
	f.receive(status("wamid.SyntheticOutbound0001", "delivered", "15550001111"))
	if got := outboundStatus(t, f, record.ID); got != "accepted" {
		t.Fatalf("status for another recipient applied: %s", got)
	}
	f.receive(status("wamid.SyntheticOutbound0001", "read", customer))
	f.receive(status("wamid.SyntheticOutbound0001", "sent", customer))
	if got := outboundStatus(t, f, record.ID); got != "read" {
		t.Fatalf("status regressed: %s", got)
	}
	if s := f.receive(status("wamid.SyntheticOutbound0001", "read", customer)); s.Duplicate != 1 {
		t.Fatal("duplicate status not deduplicated")
	}

	// Contact policy: opt-out and workspace block refuse before any request.
	before := f.sent()
	if _, err := f.store.SetConsent(ctx, f.identity.ID, currentVersion(t, f), whatsapp.ConsentInput{Status: "opted_out", Source: "Synthetic customer asked to stop", At: time.Now().Unix()}, owner("consent-out")); err != nil {
		t.Fatal(err)
	}
	if _, err := Send(ctx, f.db, f.store, in, owner("send-opted-out")); !errors.Is(err, whatsapp.ErrBlocked) {
		t.Fatalf("send to an opted-out contact: %v", err)
	}
	if f.sent() != before {
		t.Fatal("request left for an opted-out contact")
	}

	// A refused send is recorded as failed with only the numeric code.
	f2 := newFixture(t)
	if _, err := SaveSettings(fullSettings()); err != nil {
		t.Fatal(err)
	}
	f2.receive(delivery(wabaID, phoneID, []msg{{"wamid.SyntheticInbound0003", customer, time.Now().Unix()}}, nil))
	f2.reply = func(w http.ResponseWriter) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"message":"Synthetic re-engagement","type":"OAuthException","code":131047}}`))
	}
	failed, err := Send(ctx, f2.db, f2.store, SendInput{IdentityID: f2.identity.ID, DraftID: f2.draft, Confirm: true}, owner("send-refused"))
	if !errors.Is(err, ErrSendFailed) || failed.Status != "failed" || failed.ErrorCode != "131047" {
		t.Fatalf("refused send: %+v %v", failed, err)
	}
	if again, _ := Send(ctx, f2.db, f2.store, SendInput{IdentityID: f2.identity.ID, DraftID: f2.draft, Confirm: true}, owner("send-refused")); again.Status != "failed" || f2.sent() != 1 {
		t.Fatal("a failed attempt was retried automatically")
	}
}

func currentVersion(t *testing.T, f *fixture) int {
	t.Helper()
	v, err := f.db.GetValue(context.Background(), `SELECT version FROM okwhip_whatsapp_identities WHERE id=?`, f.identity.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v.Int()
}

func outboundStatus(t *testing.T, f *fixture, id int64) string {
	t.Helper()
	v, err := f.db.GetValue(context.Background(), `SELECT status FROM okwhip_whatsapp_cloud_outbound WHERE id=?`, id)
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
