package outreach

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func testSelfTestInput(index int) AmandaSelfTest {
	return AmandaSelfTest{
		Salt: strings.Repeat("0123456789abcdef", 4), ExpiresAt: 1893502800,
		Recipients: []string{"first@demo.invalid", "second@demo.invalid", "third@demo.invalid", "fourth@demo.invalid", "fifth@demo.invalid"},
		Subject:    "Delivery check · 测试", Body: "Synthetic inbox check.\nNo response required.",
		Confirmed: true, Index: &index,
	}
}

func TestAmandaSelfTestScope(t *testing.T) {
	// Independent UTF-8 vector, line feeds between fields, no trailing newline.
	const commitment = "f93072d71e7fbf328a050cdf84da54ee949cf76f58530239bdde0a06fa8f646f"
	in := testSelfTestInput(0)
	now := time.Unix(in.ExpiresAt-60, 0)
	blocked := func(label string, a AmandaSelfTest, at time.Time) {
		t.Helper()
		if _, err := a.authorizedScope(at); err == nil {
			t.Fatalf("%s accepted", label)
		}
	}
	for _, v := range []string{"", strings.ToUpper(commitment), commitment + " ", strings.Repeat("0", 64)} {
		t.Setenv(AmandaSelfTestScopeEnv, v)
		blocked("disabled or wrong commitment", in, now)
	}
	t.Setenv(AmandaSelfTestScopeEnv, commitment)
	if got, err := in.authorizedScope(now); err != nil || got != commitment {
		t.Fatalf("valid fixture rejected: %v", err)
	}
	blocked("expired", in, time.Unix(in.ExpiresAt, 0))
	blocked("over 24 hours", in, time.Unix(in.ExpiresAt-86401, 0))
	for _, edit := range []func(*AmandaSelfTest){
		func(a *AmandaSelfTest) { a.Salt = strings.Repeat("b", 64) },
		func(a *AmandaSelfTest) { a.ExpiresAt++ },
		func(a *AmandaSelfTest) { a.Recipients[0] = "other@demo.invalid" },
		func(a *AmandaSelfTest) { a.Recipients[0], a.Recipients[1] = a.Recipients[1], a.Recipients[0] },
		func(a *AmandaSelfTest) { a.Subject += "!" },
		func(a *AmandaSelfTest) { a.Body += "!" },
	} {
		changed := testSelfTestInput(0)
		edit(&changed)
		blocked("changed scope", changed, now)
	}
	for _, edit := range []func(*AmandaSelfTest){
		func(a *AmandaSelfTest) { a.Confirmed = false },
		func(a *AmandaSelfTest) { a.Index = nil },
		func(a *AmandaSelfTest) { *a.Index = -1 },
		func(a *AmandaSelfTest) { *a.Index = 1 },
		func(a *AmandaSelfTest) { *a.Index = 5 },
		func(a *AmandaSelfTest) { a.CanaryVerified = true },
		func(a *AmandaSelfTest) { a.CanaryReference = "old" },
		func(a *AmandaSelfTest) { a.Recipients = a.Recipients[:4] },
		func(a *AmandaSelfTest) { a.Recipients[4] = a.Recipients[0] },
		func(a *AmandaSelfTest) { a.Recipients[0] = "First@demo.invalid" },
		func(a *AmandaSelfTest) { a.Recipients[0] = outreachsmtp.AmandaEmail },
		func(a *AmandaSelfTest) { a.Recipients[0] = "one@demo.invalid,two@demo.invalid" },
		func(a *AmandaSelfTest) { a.Salt = strings.Repeat("z", 64) },
		func(a *AmandaSelfTest) { a.Salt = strings.ToUpper(a.Salt) },
		func(a *AmandaSelfTest) { a.Salt = a.Salt[1:] },
		func(a *AmandaSelfTest) { a.Subject += "\nBcc: other@demo.invalid" },
	} {
		changed := testSelfTestInput(0)
		edit(&changed)
		t.Setenv(AmandaSelfTestScopeEnv, changed.scope())
		blocked("invalid input even with a matching commitment", changed, now)
	}
}

// Disposable localhost Postgres only. The SMTP function is always a recording sink.
func TestAmandaSelfTestPostgres(t *testing.T) {
	if os.Getenv("OKWHIP_OUTREACH_TEST_POSTGRES") != "true" {
		t.Skip("isolated PostgreSQL fixture required")
	}
	ctx := context.Background()
	schema := "amanda_self_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	port := os.Getenv("OKWHIP_OUTREACH_TEST_PORT")
	if port == "" {
		port = "25637"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n < 1024 {
		t.Fatal("invalid fixture port")
	}
	db, err := gdb.New(gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "outreach_fixture",
		Pass: "synthetic-outreach-fixture-only", Name: "outreach_fixture", Namespace: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(table string, want int) {
		t.Helper()
		n, err := db.GetCount(ctx, "SELECT count(*) FROM "+table)
		if err != nil || n != want {
			t.Fatalf("table %s expected %d got %d (%v)", table, want, n, err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	t.Cleanup(func() { exec("DROP SCHEMA " + schema + " CASCADE") })
	exec("CREATE TABLE bm_contact_groups (id SERIAL PRIMARY KEY,name TEXT UNIQUE NOT NULL)")
	for _, list := range [][]string{suppression.SchemaStatements(), unsubscribe.SchemaStatements(), bulkmail.ConsentSchemaStatements(),
		bulkmail.CampaignSchemaStatements(), mailprovider.SchemaStatements(), mailhealth.SchemaStatements()} {
		for _, q := range list {
			exec(q)
		}
	}
	synthetic(t)
	for _, key := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED",
		"BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"} {
		t.Setenv(key, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE", "/nonexistent/fixture")
	t.Setenv(unsubscribe.PublicOriginEnv, "https://console.okwhipwholesale.com")
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	t.Setenv(outreachsmtp.EnabledEnv, "false")

	t.Setenv(amandaOwnerEnv, "7")
	t.Setenv(outreachsmtp.AliEnabledEnv, "true")
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	const box = outreachsmtp.AmandaEmail
	if _, err := mailhealth.Save(ctx, db, actor, mailhealth.Mailbox{Provider: outreachsmtp.ProviderAliyun, Email: box,
		Name: "Amanda", Password: "simple123TEST432", Limits: outreachpolicy.DefaultLimits()}); err != nil {
		t.Fatal(err)
	}
	exec("CREATE TABLE recipient_info (id BIGINT PRIMARY KEY,task_id BIGINT,recipient TEXT,is_sent INTEGER,message_id TEXT NOT NULL DEFAULT '')")
	exec("CREATE TABLE api_mail_logs (recipient TEXT,status INTEGER,send_time BIGINT)")
	exec("CREATE TABLE mailstat_message_ids (postfix_message_id TEXT PRIMARY KEY,message_id TEXT)")
	exec("CREATE TABLE mailstat_send_mails (postfix_message_id TEXT PRIMARY KEY,log_time_millis BIGINT,status TEXT,recipient TEXT,dsn TEXT)")
	in := testSelfTestInput(0)
	t.Setenv(AmandaSelfTestScopeEnv, in.scope())
	now := time.Unix(in.ExpiresAt-3600, 0).UTC()
	messages := make(chan outreachsmtp.Message, 10)
	var outcome error
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		messages <- m
		return outcome
	}}
	blocked := func(label string, who int64, a AmandaSelfTest) {
		t.Helper()
		before := len(messages)
		if _, err := s.dispatchSelfTest(ctx, db, who, a); err == nil || before != len(messages) {
			t.Fatalf("%s reached submission", label)
		}
	}
	blocked("wrong operator", actor+1, in)
	exec("INSERT INTO okwhip_bulk_ab_runs(owner_id,idempotency_key,request_hash,consent_reference,created_at,expires_at,content) VALUES (7,'fixture','hash','test',1,2,'{}')")
	blocked("open experiment", actor, in)
	exec("UPDATE okwhip_bulk_ab_runs SET closed_at=3,closed_by=7")
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email',?,'blocked','test',1,1,'7')", in.Recipients[4])
	blocked("blocked group member", actor, in)
	exec("DELETE FROM okwhip_suppressions")
	exec("INSERT INTO okwhip_bulk_mail_consent_events VALUES (?,'revoked','recipient_withdrawal','test',1,2,7)", in.Recipients[4])
	blocked("withdrawal", actor, in)
	exec("DELETE FROM okwhip_bulk_mail_consent_events")
	exec("INSERT INTO recipient_info(id,task_id,recipient,is_sent) VALUES(1,2,?,0)", in.Recipients[0])
	blocked("outstanding prior attempt", actor, in)
	exec("INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at) VALUES('campaign:2:1','mail','accepted','legacy',1,2)")
	exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('resend','legacy','complaint','other@demo.invalid',1,7)")
	blocked("previous complaint", actor, in)
	exec("DELETE FROM okwhip_mail_feedback")
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_unsubscribe_tokens", 0)

	type attempt struct {
		r   AmandaReceipt
		err error
	}
	both := make(chan attempt, 2)
	for range 2 {
		go func() { r, err := s.dispatchSelfTest(ctx, db, actor, in); both <- attempt{r, err} }()
	}
	first, other := <-both, <-both
	if first.err != nil {
		first, other = other, first
	}
	if first.err != nil || first.r.State != "accepted" || other.err == nil || len(messages) != 1 {
		t.Fatalf("expected exactly one accepted canary: %v / %v", first.err, other.err)
	}
	blocked("duplicate", actor, in)
	next := testSelfTestInput(1)
	next.CanaryReference = first.r.Reference
	blocked("unverified first receipt", actor, next)
	next.CanaryVerified = true
	next.CanaryReference = "ws-" + strings.Repeat("a", 32)
	blocked("wrong canary reference", actor, next)
	next.CanaryReference = first.r.Reference
	*next.Index = 2
	blocked("out of order", actor, next)
	*next.Index = 1
	alternate := testSelfTestInput(0)
	alternate.Subject += " changed"
	t.Setenv(AmandaSelfTestScopeEnv, alternate.scope())
	blocked("same address under a new commitment", actor, alternate)
	t.Setenv(AmandaSelfTestScopeEnv, in.scope())
	for i := 1; i < 5; i++ {
		*next.Index = i
		r, err := s.dispatchSelfTest(ctx, db, actor, next)
		if err != nil || r.State != "accepted" || r.Recipient != in.Recipients[i] {
			t.Fatalf("position %d: %v", i, err)
		}
	}
	if len(messages) != 5 {
		t.Fatal("unexpected envelope count")
	}
	for i, recipient := range in.Recipients {
		m := <-messages
		if m.To != recipient || m.Email != box || m.Name != "Amanda" || m.Subject != in.Subject || m.Body != in.Body ||
			m.Company != outreachsmtp.AmandaCompany || m.PostalAddress != outreachsmtp.AmandaPostal ||
			!strings.HasPrefix(m.UnsubscribeURL, "https://console.okwhipwholesale.com/api/okwhip/unsubscribe?token=") ||
			outreachsmtp.ProviderOf(m.Credential) != outreachsmtp.ProviderAliyun {
			t.Fatal("wrong test envelope")
		}
		row, err := db.GetOne(ctx, "SELECT evidence FROM okwhip_outreach_deliveries WHERE reference=? AND mailbox=? AND email=? AND actor=? AND state='accepted' AND evidence->>'scope'=? AND evidence->>'position'=? AND evidence->>'amanda_self_test'='true'",
			m.Reference, box, m.To, actor, in.scope(), strconv.Itoa(i))
		if err != nil || row.IsEmpty() {
			t.Fatalf("missing evidence at %d: %v", i, err)
		}
		for _, secret := range []string{in.Salt, in.Subject, "Synthetic inbox check.", m.Credential, m.UnsubscribeURL} {
			if strings.Contains(row["evidence"].String(), secret) {
				t.Fatal("test content or secret in receipt evidence")
			}
		}
	}
	count("okwhip_unsubscribe_tokens t JOIN okwhip_outreach_deliveries d ON t.task_id=d.id AND t.item_id=d.id AND t.recipient=d.email WHERE t.provenance='outreach'", 5)
	count("okwhip_bulk_mail_consent_events", 0)
	count("okwhip_mail_https_dispatch WHERE provider_id='legacy'", 1)
	count("okwhip_mail_https_dispatch", 1)
	count("recipient_info", 1)
	if st, err := s.status(ctx, db, actor, AmandaLookup{}); err != nil || st.Remaining != 0 {
		t.Fatal("daily limit was not consumed")
	}

	// On another day even a failed envelope consumes quota and prevents
	// retrying or advancing. No synthetic marketing grants are required.
	now = now.Add(24 * time.Hour)
	for _, failure := range []struct {
		err   error
		state string
	}{
		{outreachsmtp.ErrRejected, "rejected"}, {outreachsmtp.ErrUnknown, "unknown"},
	} {
		probe := testSelfTestInput(0)
		probe.ExpiresAt = now.Add(time.Hour).Unix()
		for i, recipient := range probe.Recipients {
			probe.Recipients[i] = failure.state + recipient
		}
		t.Setenv(AmandaSelfTestScopeEnv, probe.scope())
		outcome = failure.err
		r, err := s.dispatchSelfTest(ctx, db, actor, probe)
		if err != nil || r.State != failure.state {
			t.Fatalf("expected %s, got %s (%v)", failure.state, r.State, err)
		}
		blocked("failed receipt replay", actor, probe)
		*probe.Index = 1
		probe.CanaryVerified = true
		probe.CanaryReference = r.Reference
		blocked("continuing after failure", actor, probe)
	}
	if st, err := s.status(ctx, db, actor, AmandaLookup{}); err != nil || st.Enabled || st.Remaining != 3 || len(messages) != 2 {
		t.Fatal("missing failure hold or wrong remaining limit")
	}
}
