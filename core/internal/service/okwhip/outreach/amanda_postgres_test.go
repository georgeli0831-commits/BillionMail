package outreach

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

// Run only against a new disposable local fixture. SMTP is replaced by a
// recording sink. A preview must not reserve a row, sign a link or dial.
func amandaFixture(t *testing.T) (gdb.DB, func(string, ...any), func(string, int)) {
	if os.Getenv("OKWHIP_OUTREACH_TEST_POSTGRES") != "true" {
		t.Skip("isolated PostgreSQL fixture required")
	}
	ctx := context.Background()
	schema := "amanda_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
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
	for _, list := range [][]string{customerbatch.SchemaStatements(), suppression.SchemaStatements(), unsubscribe.SchemaStatements(),
		bulkmail.SchemaStatements(), bulkmail.ConsentSchemaStatements(), bulkmail.CampaignSchemaStatements(),
		mailprovider.SchemaStatements(), mailhealth.SchemaStatements(), {
			`CREATE TABLE okwhip_customer_audit_archive (kind TEXT,entity_id BIGINT,active BOOLEAN)`,
			`CREATE TABLE okwhip_sourcing_companies (id BIGINT PRIMARY KEY,name TEXT,domain TEXT,status TEXT)`,
			`CREATE TABLE okwhip_sourcing_contacts (id BIGINT PRIMARY KEY,company_id BIGINT,email TEXT)`,
			`CREATE TABLE okwhip_sourcing_import_members (batch_id BIGINT,company_id BIGINT)`,
			`CREATE TABLE okwhip_sourcing_prospects (company_id BIGINT,contact_id BIGINT,original_contact_id BIGINT)`,
			`CREATE TABLE bm_contacts (id BIGINT PRIMARY KEY,active INTEGER)`,
			`CREATE TABLE recipient_info (id BIGINT PRIMARY KEY,task_id BIGINT,recipient TEXT,is_sent INTEGER,message_id TEXT NOT NULL DEFAULT '')`,
			`CREATE TABLE api_mail_logs (recipient TEXT,status INTEGER,send_time BIGINT)`,
			`CREATE TABLE mailstat_message_ids (postfix_message_id TEXT PRIMARY KEY,message_id TEXT)`,
			`CREATE TABLE mailstat_send_mails (postfix_message_id TEXT PRIMARY KEY,log_time_millis BIGINT,status TEXT,recipient TEXT,dsn TEXT)`,
		}} {
		for _, q := range list {
			exec(q)
		}
	}

	const actor int64 = 7
	const ownerEnv = "BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID"
	const enabledEnv = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
	const box = "amanda@okwhiptrade.com"
	synthetic(t) // Test-only vault key.
	for _, key := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED",
		"BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"} {
		t.Setenv(key, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE", "/nonexistent/fixture")
	t.Setenv(unsubscribe.PublicOriginEnv, "https://console.okwhipwholesale.com")
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	t.Setenv(ownerEnv, strconv.FormatInt(actor, 10))
	t.Setenv(enabledEnv, "false")
	t.Setenv(outreachsmtp.EnabledEnv, "false")
	t.Setenv(outreachsmtp.AliEnabledEnv, "true")
	if _, err := mailhealth.Save(ctx, db, actor, mailhealth.Mailbox{Provider: outreachsmtp.ProviderAliyun, Email: box,
		Name: "Amanda", Password: "simple123TEST432", Limits: outreachpolicy.DefaultLimits(), Active: false}); err != nil {
		t.Fatal(err)
	}

	return db, exec, count
}

func TestAmandaPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	const ownerEnv = "BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID"
	const enabledEnv = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
	const box = "amanda@okwhiptrade.com"
	// The review is created through the same entry point as table selection.
	// Only two members of the reviewed list are selected for actual dispatch.
	requested := []string{"Buyer@east.invalid", "chef@west.invalid", "hold@third.invalid", "next@fourth.invalid", "stop@fifth.invalid"}
	const outside = "outside@extra.invalid"
	const noGrant = "no-grant@none.invalid"
	for _, email := range append(slices.Clone(requested), outside) {
		if _, err := bulkmail.RecordConsent(ctx, db, actor, bulkmail.ConsentInput{Email: email, Source: "recipient_reply",
			Reference: "Synthetic request for the culinary product sheet", OccurredAt: time.Now().Add(-time.Hour).Unix(), Explicit: true}); err != nil {
			t.Fatal(err)
		}
	}
	sheet := append(slices.Clone(requested), noGrant)
	slices.Reverse(sheet) // The owner chooses a different order from the original spreadsheet.
	review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(sheet, "\n"),
		IdempotencyKey: "035c037e-d8ba-419c-9bed-00314fe44efb"})
	if err != nil {
		t.Fatal(err)
	}
	in := AmandaDraft{ReviewID: review.ID, Recipients: requested[:2:2], BatchReviewed: true,
		Subject: "Requested culinary product information",
		Body:    "Thank you for requesting our culinary product information. Please confirm which packaging specifications you need."}
	now := time.Date(2030, 1, 7, 15, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var sent []outreachsmtp.Message
	var result error
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, m)
		if m.Email != box || m.Name != "Amanda" || outreachsmtp.ProviderOf(m.Credential) != outreachsmtp.ProviderAliyun ||
			outreachsmtp.CheckCredential(m.Email, m.Credential) != nil || !strings.HasPrefix(m.UnsubscribeURL, "https://console.okwhipwholesale.com/api/okwhip/unsubscribe?token=") {
			t.Error("invalid Amanda mailbox, credential or one-click link")
		}
		return result
	}}
	preview := func(d AmandaDraft) AmandaPreview {
		t.Helper()
		p, err := s.preview(ctx, db, actor, d)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Enabled || p.Fingerprint == "" || p.ExpiresAt <= now.Unix() || p.ReviewID != d.ReviewID || !slices.Equal(p.Recipients, d.Recipients) {
			t.Fatalf("selected members could not be confirmed: %s", p.BlockReason)
		}
		return p
	}
	status := func() AmandaStatus {
		t.Helper()
		st, err := s.status(ctx, db, actor, AmandaLookup{ReviewID: review.ID})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	confirm := func(d AmandaDraft, p AmandaPreview, index int) AmandaConfirm {
		return AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Confirmed: true, Index: &index}
	}
	blocked := func(label string, user int64, c AmandaConfirm) {
		t.Helper()
		before := len(sent)
		if _, err := s.dispatch(ctx, db, user, c); err == nil || len(sent) != before {
			t.Fatalf("%s was not blocked before SMTP", label)
		}
	}

	locked, err := s.preview(ctx, db, actor, in)
	if err != nil || locked.Enabled || locked.BlockReason == "" {
		t.Fatalf("disabled channel did not allow a locked preview: %v", err)
	}
	t.Setenv(enabledEnv, "true")
	blocked("locked preview reused after activation", actor, confirm(in, locked, 0))
	p := preview(in)
	if p.Company != "Fangchenggang Huaou Gas Co.,Ltd" || !strings.Contains(p.PostalAddress, "538004") ||
		!strings.Contains(p.Footer, p.Company) || !strings.Contains(p.DisplayName, "Amanda") || p.Sender != box || p.ReplyTo != box ||
		p.DailyLimit != 5 || p.Remaining != 5 {
		t.Fatal("reviewed Amanda identity, company, postal address or initial allowance incorrect")
	}
	c := confirm(in, p, 0)
	limit := 2000
	change := AmandaLimitChange{DailyLimit: &limit, Confirmed: true}
	if ok, _ := SetAmandaLimit(ctx, db, actor+1, change); ok {
		t.Fatal("non-owner set limit")
	}
	if ok, err := SetAmandaLimit(ctx, db, actor, change); !ok || err != nil || status().Remaining != 2000 || !status().CanSetLimit {
		t.Fatalf("owner limit not applied: %v", err)
	}
	blocked("limit changed", actor, c)
	limit = 2001
	if ok, _ := SetAmandaLimit(ctx, db, actor, change); ok {
		t.Fatal("above plan limit")
	}
	limit = 0
	if ok, err := SetAmandaLimit(ctx, db, actor, change); !ok || err != nil || status().Remaining != 5 {
		t.Fatalf("could not restore weekly limits: %v", err)
	}
	blocked("changed and restored limit invalidates old preview", actor, c)
	p = preview(in)
	c = confirm(in, p, 0)
	blocked("another operator", actor+1, c)
	if _, err := s.status(ctx, db, actor+1, AmandaLookup{ReviewID: review.ID}); err == nil {
		t.Fatal("review visible to a different operator")
	}
	for _, change := range []struct {
		label string
		edit  func(*AmandaConfirm)
	}{
		{"missing confirmation", func(c *AmandaConfirm) { c.Confirmed = false }},
		{"missing batch review", func(c *AmandaConfirm) { c.BatchReviewed = false }},
		{"changed subject", func(c *AmandaConfirm) { c.Subject += " changed" }},
		{"changed body", func(c *AmandaConfirm) { c.Body += " changed" }},
		{"wrong proof", func(c *AmandaConfirm) { c.Fingerprint += "x" }},
		{"different delivery address case", func(c *AmandaConfirm) { c.Recipients = []string{strings.ToLower(requested[0]), requested[1]} }},
		{"other selection", func(c *AmandaConfirm) { c.Recipients = requested[2:4] }},
		{"reordered selection", func(c *AmandaConfirm) { c.Recipients = []string{requested[1], requested[0]} }},
		{"missing position", func(c *AmandaConfirm) { c.Index = nil }},
	} {
		changed := c
		change.edit(&changed)
		blocked(change.label, actor, changed)
	}
	for _, index := range []int{-1, 1, 2} {
		blocked("out of sequence", actor, confirm(in, p, index))
	}
	for _, members := range [][]string{{outside}, {requested[0], requested[0]}} {
		bad := in
		bad.Recipients = members
		if b, err := s.preview(ctx, db, actor, bad); err == nil && b.Enabled {
			t.Fatalf("member outside approved selection could be confirmed: %v", members)
		}
	}
	now = time.Unix(p.ExpiresAt+1, 0)
	blocked("expired proof", actor, c)
	p = preview(in)
	c = confirm(in, p, 0)
	for _, gate := range []struct{ key, value string }{
		{enabledEnv, "false"}, {ownerEnv, ""}, {ownerEnv, "8"}, {outreachsmtp.AliEnabledEnv, "false"},
		{"BILLIONMAIL_OKWHIP_U2_ENABLED", "false"}, {"OKWHIP_AB_TEST_RECIPIENTS", strings.Join(requested, ",")},
	} {
		old := os.Getenv(gate.key)
		t.Setenv(gate.key, gate.value)
		blocked(gate.key, actor, c)
		t.Setenv(gate.key, old)
	}
	exec("INSERT INTO okwhip_bulk_ab_runs(owner_id,idempotency_key,request_hash,consent_reference,created_at,expires_at,content) VALUES (7,'key','hash','synthetic',1,2,'{}')")
	blocked("open self-test", actor, c)
	exec("UPDATE okwhip_bulk_ab_runs SET closed_at=3,closed_by=7")
	exec("UPDATE okwhip_outreach_mailboxes SET name='Other Person'")
	blocked("changed sender identity", actor, c)
	exec("UPDATE okwhip_outreach_mailboxes SET name='Amanda'")
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('domain','west.invalid','synthetic hold','fixture',1,1,'7')")
	blocked("second recipient suppressed after approval", actor, c)
	exec("DELETE FROM okwhip_suppressions WHERE kind='domain' AND value='west.invalid'")

	revoke := in
	revoke.Recipients = requested[4:]
	beforeWithdrawal := preview(revoke)
	if _, err := bulkmail.RevokeConsent(ctx, db, actor, bulkmail.ConsentRevokeInput{Email: requested[4],
		Reference: "Synthetic withdrawal after preview", OccurredAt: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	blocked("withdrawn since preview", actor, confirm(revoke, beforeWithdrawal, 0))
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_unsubscribe_tokens", 0)
	if len(sent) != 0 {
		t.Fatal("preview or blocked confirmation reached SMTP")
	}

	// A double-click and a network replay must only produce one envelope.
	p = preview(in)
	c = confirm(in, p, 0)
	type attempt struct {
		r   AmandaReceipt
		err error
	}
	results := make(chan attempt, 2)
	for range 2 {
		go func() { r, err := s.dispatch(ctx, db, actor, c); results <- attempt{r, err} }()
	}
	first, other := <-results, <-results
	if first.err != nil || first.r.State != "accepted" {
		first, other = other, first
	}
	if first.err != nil || first.r.State != "accepted" || len(sent) != 1 || first.r.Reference != sent[0].Reference {
		t.Fatalf("first confirmation produced %d envelopes (%v, %v)", len(sent), first.err, other.err)
	}
	if replay, err := s.dispatch(ctx, db, actor, c); len(sent) != 1 || err == nil && replay.Reference != first.r.Reference {
		t.Fatal("replay produced another delivery")
	}
	blocked("interval", actor, confirm(in, p, 1))
	now = now.Add(time.Minute)
	second, err := s.dispatch(ctx, db, actor, confirm(in, p, 1))
	if err != nil || second.State != "accepted" || len(sent) != 2 {
		t.Fatalf("confirmed second recipient did not get exactly one envelope: %v", err)
	}
	if sent[0].Reference == sent[1].Reference || sent[0].UnsubscribeURL == sent[1].UnsubscribeURL {
		t.Fatal("shared reply reference or opt-out token")
	}
	for i, r := range []AmandaReceipt{first.r, second} {
		m := sent[i]
		if r.Reference != m.Reference || !strings.HasPrefix(r.Reference, "ws-") || r.Recipient != in.Recipients[i] || m.To != r.Recipient ||
			m.Subject != p.Subject || m.Body != p.Body || m.Company != p.Company || m.PostalAddress != p.PostalAddress {
			t.Fatalf("envelope %d did not match the preview and receipt", i)
		}
		// Same tuple used by IMAP when binding a reply to an accepted message.
		n, err := db.GetCount(ctx, "SELECT count(*) FROM okwhip_outreach_deliveries WHERE reference=? AND email=? AND mailbox=? AND state='accepted' AND actor=?",
			m.Reference, strings.ToLower(m.To), box, actor)
		if err != nil || n != 1 {
			t.Fatalf("unmatchable reply reference for envelope %d: %v", i, err)
		}
	}
	count("okwhip_unsubscribe_tokens t JOIN okwhip_outreach_deliveries d ON t.task_id=d.id AND t.item_id=d.id AND t.recipient=d.email WHERE t.provenance='outreach'", 2)
	if st := status(); st.Remaining != 3 || len(st.Receipts) != 2 {
		t.Fatalf("expected two receipts and three remaining, got %d and %d", len(st.Receipts), st.Remaining)
	}
	if ok, err := mailhealth.Record(ctx, db, actor, mailhealth.Event{Line: mailhealth.Outreach, Reference: first.r.Reference, Kind: "reply"}); err != nil || !ok {
		t.Fatalf("accepted receipt could not record a reply: %v", err)
	}
	count("okwhip_mail_feedback f JOIN okwhip_outreach_deliveries d USING(reference,mailbox) WHERE f.kind='reply' AND d.email='buyer@east.invalid'", 1)

	now = now.Add(time.Minute)
	// Another operator's unrelated accepted receipts consume the same mailbox quota.
	pending := in
	pending.Recipients = requested[2:4]
	next := preview(pending)
	exec("INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor) "+
		"SELECT 'fixture-'||n,'quota'||n||'@extra.invalid','extra.invalid',?, ?,?,'accepted',?,'{}',8 FROM generate_series(1,3) AS n",
		box, now.Unix(), now.Unix(), now.Unix())
	if st := status(); st.Remaining != 0 {
		t.Fatal("mailbox daily allowance was not exhausted")
	}
	blocked("quota consumed after preview", actor, confirm(pending, next, 0))
	exec("DELETE FROM okwhip_outreach_deliveries WHERE reference LIKE 'fixture-%'")

	// Simulate a disconnect after DATA. Never retry it or proceed to the next member.
	result = outreachsmtp.ErrUnknown
	next = preview(pending)
	uncertain := confirm(pending, next, 0)
	lost, err := s.dispatch(ctx, db, actor, uncertain)
	if err != nil || lost.State != "unknown" || len(sent) != 3 || sent[2].To != pending.Recipients[0] || lost.Reference != sent[2].Reference {
		t.Fatalf("unexpected receipt or order of attempts after a disconnect: %v", err)
	}
	count("okwhip_outreach_deliveries WHERE state='unknown' AND email='hold@third.invalid'", 1)
	blocked("unknown replay", actor, uncertain)
	blocked("following an unknown receipt", actor, confirm(pending, next, 1))
	count("okwhip_outreach_deliveries", 3)
	count("okwhip_mail_https_dispatch", 0)
	count("recipient_info", 0)
	count("okwhip_bulk_campaigns", 0)

	// Another table distinguishes reviewable accepted history from uncertain
	// submissions. It must not forget the previous recipient's timestamp.
	fresh, err := bulkmail.PreviewManual(ctx, db, strings.Join(requested[:4], "\n"))
	if err != nil || len(fresh.Rows) != 4 {
		t.Fatalf("repeat table preview: %v", err)
	}
	if fresh.Rows[0].Reason != "positive_send_evidence" || fresh.Rows[1].Reason != "positive_send_evidence" ||
		fresh.Rows[2].Reason != "pending_or_unknown_send" || fresh.Rows[3].Status != bulkmail.StatusEligible ||
		!bulkmail.AmandaReviewRecipient(fresh.Rows[0]) || bulkmail.AmandaReviewRecipient(fresh.Rows[2]) {
		t.Fatal("new table did not retain the per-address history of this selection")
	}
	// Consume the actual first envelope's private link locally. Repeating it
	// must suppress only that address and keep a single audit entry.
	_, token, _ := strings.Cut(sent[0].UnsubscribeURL, "?token=")
	for _, again := range []bool{false, true} {
		optOut, err := unsubscribe.New(db).Consume(ctx, token, nil)
		if err != nil || optOut.Existing != again || optOut.Entry.Value != strings.ToLower(sent[0].To) {
			t.Fatalf("unexpected one-click opt-out result (repeat=%v): %v", again, err)
		}
	}
	count("okwhip_suppressions", 1)
	count("okwhip_unsubscribe_audit", 1)
}
