package bulkmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	abSyntheticSender    = "notice@mail.example.org"
	abSyntheticRecipient = "one@gmail.com"
	abSyntheticMessageID = "<synthetic-proof@mail.example.org>"
	abSyntheticPostal    = "100 Fictional Fixture Lane, The City, US 11111"
	abSyntheticOrigin    = "https://mail.example.org"
	abSyntheticToken     = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	abSyntheticLink      = "<" + abSyntheticOrigin + unsubscribe.PublicPath + "?token=" + abSyntheticToken + ">"
)

func abFixtureHeaders(recipient, messageID string) string {
	return fmt.Sprintf(`Delivered-To: %[1]s
From: A Fixture <notice@mail.example.org>
To: %[1]s
Message-ID: %[2]s
Authentication-Results: mx.google.com;
 dkim=pass header.i=@example.org header.s=test header.b=abcdef12;
 dkim=pass header.i=@unrelated.net header.s=other header.b=98765432;
 spf=pass (mx.google.com: test) smtp.mailfrom=bounces@mail.example.org;
 dmarc=pass (p=NONE) header.from=example.org
DKIM-Signature: v=1; d=example.org; s=test;
 h=from:to:message-id:list-unsubscribe:
 list-unsubscribe-post; b=abcdef1234567890;
DKIM-Signature: v=1; d=unrelated.net; s=other;
 h=from:to:list-unsubscribe:list-unsubscribe-post; b=9876543212345678;
List-Unsubscribe: %[3]s
List-Unsubscribe-Post: List-Unsubscribe=One-Click`, recipient, messageID, abSyntheticLink)
}

func TestABCanaryRequiresMatchingAlignedHeaderCoverage(t *testing.T) {
	valid := abFixtureHeaders(abSyntheticRecipient, abSyntheticMessageID)
	receipt := ABReceipt{Email: abSyntheticRecipient}
	if results, err := abCheckedHeaders(valid, receipt, abSyntheticSender, abSyntheticLink); err != nil || results.SPF != "pass" || results.DMARC != "pass" {
		t.Fatalf("matching signature rejected: %#v, %v", results, err)
	}
	for name, test := range map[string][2]string{
		"other Gmail result":          {"mx.google.com;", "bogus.example.org;"},
		"other recipient":             {"Delivered-To: " + abSyntheticRecipient, "Delivered-To: other@gmail.com"},
		"redirect or non-HTTPS":       {"https://mail.example.org", "http://mail.example.org"},
		"incomplete signing":          {" list-unsubscribe-post; b=abcdef", " subject; b=abcdef"},
		"different passing signature": {"header.b=abcdef12", "header.b=notmatch"},
		"misaligned header":           {"header.i=@example.org", "header.i=@example.net"},
		"unauthenticated message":     {"dmarc=pass", "dmarc=fail"},
		"SPF fail":                    {"spf=pass", "spf=fail"},
		"SPF softfail":                {"spf=pass", "spf=softfail"},
		"SPF not checked":             {"spf=pass", "spf=none"},
		"SPF invalid suffix":          {"spf=pass", "spf=pass-invalid"},
		"ambiguous SPF":               {"spf=pass", "spf=fail; spf=pass"},
		"ambiguous DMARC":             {"dmarc=pass", "dmarc=fail; dmarc=pass"},
		"duplicate From":              {"From: A", "From: A <spam@fixture.invalid>\nFrom: A"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(valid, test[0], test[1], 1)
			if _, err := abCheckedHeaders(raw, receipt, abSyntheticSender, abSyntheticLink); !errors.Is(err, ErrABProof) {
				t.Fatalf("unsafe proof accepted: %v", err)
			}
		})
	}
}

func TestABBDelayRequiresFiveReceipts(t *testing.T) {
	var receipts []ABReceipt
	for i := 1; i <= abCount; i++ {
		receipts = append(receipts, ABReceipt{Position: i, State: "accepted", ProviderID: fmt.Sprint("fixture-", i), AcceptedAt: int64(100 + i)})
	}
	if got := abBNotBefore(receipts); got != 706 {
		t.Fatalf("want 706, got %d", got)
	}
	if got := abBNotBefore(receipts[:4]); got != 0 {
		t.Fatalf("four recipients unlocked B: %d", got)
	}
	receipts[4].State = "unknown"
	if got := abBNotBefore(receipts); got != 0 {
		t.Fatalf("uncertain receipt unlocked B: %d", got)
	}
}

func verifyABRun(t *testing.T, ctx context.Context, db gdb.DB) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	senders := strings.Split("canary@gmail.com,b@fixture.invalid,c@fixture.invalid,d@fixture.invalid,e@fixture.invalid", ",")
	t.Setenv(abCohortEnv, strings.Join(senders, ","))
	t.Setenv(unsubscribe.PublicOriginEnv, abSyntheticOrigin)
	var now int64 = 1200000000
	originalClock, originalSettings, originalHashes := abNow, abSettings, abTemplateHashes
	t.Cleanup(func() { abNow, abSettings, abTemplateHashes = originalClock, originalSettings, originalHashes })
	abNow = func() time.Time { return time.Unix(now, 0) }
	abSettings = func() (mailprovider.SettingsView, error) {
		return mailprovider.SettingsView{PostalAddress: abSyntheticPostal}, nil
	}

	exec("ALTER TABLE email_templates ADD COLUMN subject TEXT DEFAULT ''")
	for _, statement := range unsubscribe.SchemaStatements() {
		exec(statement)
	}
	a := "<p>Hi there</p><p>okwhip Wholesale<br>" + abSyntheticPostal + `</p><a href="{{ UnsubscribeURL . }}">Unsubscribe</a>`
	b := strings.Replace(a, "<p>Hi there</p>", "<p style=\"color:green\">Hi there</p>", 1)
	abTemplateHashes = [2]string{abHash([]byte(a)), abHash([]byte(b))}
	exec("INSERT INTO email_templates(id,temp_name,subject,content) VALUES (2,'A',?,?),(3,'B',?,?)", abSubject, a, abSubject+" (B)", b)
	in := ABPrepareInput{Recipients: senders, ConsentReference: "synthetic closed-cohort approval",
		Confirmed: true, Sender: abSyntheticSender, PostalAddress: abSyntheticPostal, TemplateAID: 2, TemplateBID: 3,
		IdempotencyKey: "synthetic-closed-cohort-key"}
	invalid := in
	invalid.Recipients = []string{"wrong@fixture.invalid", senders[1], senders[2], senders[3], senders[4]}
	if _, err := PrepareAB(ctx, db, 9, invalid); !errors.Is(err, ErrABInput) {
		t.Fatalf("unlisted recipient allowed: %v", err)
	}
	if _, err := CampaignDetails(ctx, db, CampaignInput{}); !errors.Is(err, ErrCampaignPolicy) {
		t.Fatalf("scope did not pause ordinary campaign before preparation: %v", err)
	}
	run, err := PrepareAB(ctx, db, 9, in)
	if err != nil || run.ID <= 0 || len(run.Variants) != 2 || len(run.Variants[0].Recipients) != abCount {
		t.Fatalf("prepare: %#v %v", run, err)
	}
	again, err := PrepareAB(ctx, db, 9, in)
	if err != nil || again.ID != run.ID {
		t.Fatalf("non-idempotent preparation: %#v %v", again, err)
	}
	if _, err := GetAB(ctx, db, 20, run.ID); !errors.Is(err, ErrABRun) {
		t.Fatalf("exposed private whitelist to another actor: %v", err)
	}
	detailA, err := ABDetails(ctx, db, 9, run.ID, "A")
	if err != nil || detailA.TrackOpen || detailA.TrackClick ||
		!strings.Contains(detailA.HTML, "__OKWHIP_U2_UNSUBSCRIBE_URL__") || detailA.TemplateSHA256 != abTemplateHashes[0] {
		t.Fatalf("A preview: %#v %v", detailA, err)
	}
	confirm := ABConfirm{RunID: run.ID, Variant: "A", Fingerprint: detailA.Fingerprint, Confirmed: true}
	queued, err := QueueAB(ctx, db, 9, confirm)
	if err != nil || queued.RecipientCount != abCount {
		t.Fatalf("queue A: %#v %v", queued, err)
	}
	replay, err := QueueAB(ctx, db, 9, confirm)
	if err != nil || replay.TaskID != queued.TaskID {
		t.Fatalf("queue replay: %#v %v", replay, err)
	}
	aIDs, err := db.GetAll(ctx, "SELECT position,recipient_id FROM okwhip_bulk_ab_recipients WHERE task_id=? ORDER BY position", queued.TaskID)
	if err != nil || len(aIDs) != abCount {
		t.Fatalf("A membership: %#v %v", aIDs, err)
	}
	check := func(task, item int64, address string) error {
		return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			return CheckCampaignRecipient(ctx, tx, task, item, address)
		})
	}
	first := aIDs[0]["recipient_id"].Int64()
	second := aIDs[1]["recipient_id"].Int64()
	if err := check(queued.TaskID, first, senders[0]); err != nil {
		t.Fatalf("first canary failed policy: %v", err)
	}
	if err := check(queued.TaskID, first, senders[1]); !errors.Is(err, ErrABHeld) {
		t.Fatalf("wrong recipient used the first canary: %v", err)
	}
	if err := check(queued.TaskID, second, senders[1]); !errors.Is(err, ErrABHeld) {
		t.Fatalf("second A escaped canary hold: %v", err)
	}
	record := func(item int64, state, provider, msg string) {
		exec(`INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at)
 VALUES (?,?,?,?,?,?) ON CONFLICT(dispatch_key) DO UPDATE SET state=EXCLUDED.state,provider_id=EXCLUDED.provider_id,
 updated_at=EXCLUDED.updated_at`, fmt.Sprintf("campaign:%d:%d", queued.TaskID, item), msg, state, provider, now, now)
	}
	record(first, "accepted", "synthetic-canary", abSyntheticMessageID)
	request, err := json.Marshal(map[string]any{"headers": map[string]string{
		"List-Unsubscribe":      abSyntheticLink,
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}})
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE okwhip_mail_https_dispatch SET payload=? WHERE dispatch_key=?", request, fmt.Sprintf("campaign:%d:%d", queued.TaskID, first))
	exec(`INSERT INTO okwhip_unsubscribe_tokens
 (token_hash,purpose,recipient,group_id,api_template_id,task_id,log_id,item_id,provenance,issued_at,expires_at,created_at,updated_at)
 SELECT ?,'unsubscribe',?,group_id,0,id,0,?,'synthetic',?,?,?,? FROM email_tasks WHERE id=?`,
		abHash([]byte(abSyntheticToken)), senders[0], first, now, now+86400, now, now, queued.TaskID)
	proof := ABProof{RunID: run.ID, ProviderID: "synthetic-canary", ProofReference: "Gmail synthetic captured headers",
		Confirmed: true, Headers: abFixtureHeaders(senders[0], "<provider-rewritten@example.org>")}
	if result, err := ConfirmABProof(ctx, db, 9, proof); err != nil || result.CanaryVerifiedAt != now {
		t.Fatalf("canary proof: %#v %v", result, err)
	}
	if err := check(queued.TaskID, second, senders[1]); err != nil {
		t.Fatalf("approval did not release remaining A rows: %v", err)
	}
	record(second, "rejected", "", "<fixture-row-two@example.org>")
	if err := check(queued.TaskID, second, senders[1]); !errors.Is(err, ErrABRejected) {
		t.Fatalf("rejected send would retry: %v", err)
	}
	for i, row := range aIDs[1:] {
		record(row["recipient_id"].Int64(), "accepted", fmt.Sprintf("synthetic-a-%d", i), fmt.Sprintf("<a-%d@example.org>", i))
	}
	latest := now
	now = latest + 600
	detailB, err := ABDetails(ctx, db, 9, run.ID, "B")
	if err != nil || !detailB.TrackOpen || !detailB.TrackClick || detailB.NotBefore != latest+601 {
		t.Fatalf("B preview: %#v %v", detailB, err)
	}
	confirmB := ABConfirm{RunID: run.ID, Variant: "B", Fingerprint: detailB.Fingerprint, Confirmed: true}
	if _, err := QueueAB(ctx, db, 9, confirmB); !errors.Is(err, ErrABHeld) {
		t.Fatalf("B queue released within real 600-second wait: %v", err)
	}
	now++
	queuedB, err := QueueAB(ctx, db, 9, confirmB)
	if err != nil || queuedB.TaskID == queued.TaskID || queuedB.RecipientCount != abCount {
		t.Fatalf("queue B: %#v %v", queuedB, err)
	}
	result, err := GetAB(ctx, db, 9, 0)
	if err != nil || result.BNotBefore != now || result.CanarySPF != "pass" || result.Variants[1].TaskID != queuedB.TaskID {
		t.Fatalf("status: %#v %v", result, err)
	}
	item, err := db.GetValue(ctx, "SELECT recipient_id FROM okwhip_bulk_ab_recipients WHERE task_id=? AND position=1", queuedB.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	now--
	if err := check(queuedB.TaskID, item.Int64(), senders[0]); !errors.Is(err, ErrABHeld) {
		t.Fatalf("B dispatch missed the transactional wait check: %v", err)
	}
	now++
	if err := check(queuedB.TaskID, item.Int64(), senders[0]); err != nil {
		t.Fatalf("eligible B dispatch blocked: %v", err)
	}
	exec(`INSERT INTO okwhip_suppressions (kind,value,reason,source,created_at,updated_at,created_by)
 VALUES ('email',?,'synthetic','manual',1,1,'test')`, senders[0])
	if err := check(queuedB.TaskID, item.Int64(), senders[0]); !suppression.IsSuppressed(err) {
		t.Fatalf("B ignored latest opt-out: %v", err)
	}
	now = run.ExpiresAt
	t.Setenv(abCohortEnv, "")
	if _, err := CampaignDetails(ctx, db, CampaignInput{}); !errors.Is(err, ErrCampaignPolicy) {
		t.Fatalf("expired experiment allowed ordinary marketing: %v", err)
	}
	if err := CloseAB(ctx, db, 9, run.ID); err != nil {
		t.Fatalf("explicit closure failed: %v", err)
	}
	if _, err := CampaignDetails(ctx, db, CampaignInput{}); !errors.Is(err, ErrCampaignChanged) {
		t.Fatalf("ordinary review did not reach its usual validation after supervised closure: %v", err)
	}
}
