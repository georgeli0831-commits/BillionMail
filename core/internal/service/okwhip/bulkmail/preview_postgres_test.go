package bulkmail

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestPostgresBulkMailPreview(t *testing.T) {
	if os.Getenv("OKWHIP_BULK_PREVIEW_TEST_POSTGRES") != "true" {
		t.Skip("isolated preview database required")
	}
	t.Run("two_versions", func(t *testing.T) { verifyBulkPreviewFixture(t, false) })
	t.Run("a_only", func(t *testing.T) { verifyBulkPreviewFixture(t, true) })
}

func verifyBulkPreviewFixture(t *testing.T, aOnly bool) {
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv(abCohortEnv, "")
	ctx := context.Background()
	port := os.Getenv("OKWHIP_BULK_PREVIEW_TEST_PORT")
	if port == "" {
		port = "25497"
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bulk_preview_fixture",
		Pass: "synthetic-bulk-preview-fixture-only", Name: "bulk_preview_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	node.Namespace = fmt.Sprintf("bulk_preview_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+node.Namespace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+node.Namespace+" CASCADE") })
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	fixture := append(customerbatch.SchemaStatements(), suppression.SchemaStatements()...)
	fixture = append(fixture, mailprovider.SchemaStatements()...)
	fixture = append(fixture, SchemaStatements()...)
	fixture = append(fixture, ConsentSchemaStatements()...)
	fixture = append(fixture, CampaignSchemaStatements()...)
	fixture = append(fixture,
		`CREATE TABLE okwhip_sourcing_companies (id BIGINT PRIMARY KEY,name TEXT,domain TEXT,status TEXT)`,
		`CREATE TABLE okwhip_sourcing_contacts (id BIGINT PRIMARY KEY,company_id BIGINT,email TEXT)`,
		`CREATE TABLE okwhip_sourcing_import_members (batch_id BIGINT,company_id BIGINT)`,
		`CREATE TABLE okwhip_sourcing_prospects (company_id BIGINT,contact_id BIGINT,original_contact_id BIGINT)`,
		`CREATE TABLE bm_contacts (id BIGINT PRIMARY KEY,active INTEGER)`,
		`CREATE TABLE recipient_info (id BIGINT PRIMARY KEY,task_id BIGINT,recipient TEXT,is_sent INTEGER,message_id TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE okwhip_outreach_deliveries (email TEXT,state TEXT,sent_at BIGINT)`,
		`CREATE TABLE api_mail_logs (recipient TEXT,status INTEGER,send_time BIGINT)`,
		`CREATE TABLE mailstat_message_ids (postfix_message_id TEXT PRIMARY KEY,message_id TEXT)`,
		`CREATE TABLE mailstat_send_mails (postfix_message_id TEXT PRIMARY KEY,log_time_millis BIGINT,status TEXT,recipient TEXT,dsn TEXT)`,
		`CREATE TABLE okwhip_customer_audit_archive (kind TEXT,entity_id BIGINT,active BOOLEAN)`,
		`INSERT INTO okwhip_customer_batches (id,batch_date,daily_sequence,name,family,operation,origin_kind,origin_id,status,storage_mode,created_at,updated_at)
 VALUES (1,'2026-12-02',1,'Synthetic import','customs','import','import','9','completed','stored',1,1),
 (2,'2026-12-02',2,'Synthetic preview','search_engine','preview','discovery','10','completed','ephemeral',1,1)`,
		`INSERT INTO okwhip_sourcing_companies VALUES (1,'A','a.invalid','approved'),(2,'B','b.invalid','review'),
 (3,'C','c.invalid','candidate'),(4,'D','d.invalid','candidate'),(5,'E','e.invalid','candidate'),(6,'F','f.invalid','candidate'),
 (7,'Outside batch','outside.invalid','candidate'),(8,'Archived','archived.invalid','candidate'),
 (9,'SMTP recipient','smtp.invalid','candidate')`,
		`INSERT INTO okwhip_sourcing_import_members VALUES (9,1),(9,2),(9,3),(9,4),(9,5),(9,6),(9,8),(9,9)`,
		`INSERT INTO okwhip_sourcing_contacts VALUES (1,1,'Shared@Example.invalid'),(2,2,'shared@example.invalid'),
 (3,3,'blocked@sub.stop.invalid'),(4,4,'quiet@example.invalid'),(5,5,'uncertain@example.invalid'),(8,8,'archive@example.invalid'),
 (9,9,'legacy@smtp.invalid')`,
		`INSERT INTO okwhip_suppressions (kind,value,reason,source,created_at,updated_at,created_by)
 VALUES ('domain','stop.invalid','synthetic','manual',1,1,'test')`,
		`INSERT INTO okwhip_customer_audit_archive VALUES ('company_contact',2,TRUE),('company_contact',8,TRUE)`,
		`INSERT INTO recipient_info VALUES (1,20,'SHARED@example.invalid',1,''),(2,20,'uncertain@example.invalid',1,'bounced'),
 (3,21,'legacy@smtp.invalid',1,'legacy')`,
		`INSERT INTO mailstat_message_ids VALUES ('q1','legacy'),('q2','bounced'),('q3','legacy')`,
		`INSERT INTO mailstat_send_mails VALUES ('q1',145000,'sent','legacy@smtp.invalid','2.0.0'),
 ('q2',160000,'bounced','uncertain@example.invalid','5.4.0'),('q3',290000,'sent','different@smtp.invalid','2.0.0')`,
		`INSERT INTO okwhip_mail_https_dispatch (dispatch_key,message_id,state,provider_id,created_at,updated_at)
 VALUES ('campaign:20:1','synthetic-one','accepted','synthetic-provider-id',110,120),
 ('campaign:20:2','synthetic-two','unknown','',133,134)`,
		`INSERT INTO api_mail_logs VALUES ('shared@example.invalid',2,100),('quiet@example.invalid',4,0)`,
	)
	for _, statement := range fixture {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	result, err := Preview(ctx, db, PreviewInput{BatchID: 1, CompanyIDs: []int64{1, 2, 3, 4, 5, 6, 8, 9}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 7 || result.BatchID != 1 {
		t.Fatalf("unexpected size %#v", result)
	}
	reasons := []string{"positive_send_evidence", "suppressed", "missing_email_opt_in", "pending_or_unknown_send", "missing_email", "archived_duplicate", "positive_send_evidence"}
	for index, reason := range reasons {
		if result.Rows[index].Reason != reason || result.Rows[index].Status == StatusEligible {
			t.Fatalf("row %d: expected %s, got %#v", index, reason, result.Rows[index])
		}
	}
	first := result.Rows[0]
	if !reflect.DeepEqual(first.CompanyIDs, []int64{1, 2}) || first.DeliveryAddress != "Shared@example.invalid" ||
		first.LastSentAt != 120 || first.HistorySource != "campaign_https" {
		t.Fatalf("wrong grouping or send evidence: %#v", first)
	}
	if legacy := result.Rows[6]; legacy.LastSentAt != 145 || legacy.HistorySource != historyCampaignSMTP {
		t.Fatalf("wrong SMTP send evidence: %#v", legacy)
	}
	for _, input := range []PreviewInput{
		{BatchID: 1, CompanyIDs: []int64{1, 7}},
		{BatchID: 1, CompanyIDs: []int64{1, 1}},
		{BatchID: 2, CompanyIDs: []int64{1}},
	} {
		if result, err := Preview(ctx, db, input); !errors.Is(err, customerbatch.ErrInvalid) || len(result.Rows) != 0 {
			t.Fatalf("invalid selection got %#v, %v", result, err)
		}
	}

	batchPage, err := customerbatch.List(ctx, db, customerbatch.ListInput{OriginKind: "import", OriginID: "9", Limit: 50})
	if err != nil || len(batchPage.List) != 1 || batchPage.List[0].ID != 1 {
		t.Fatalf("exact import batch lookup got %#v, %v", batchPage, err)
	}
	if _, err := customerbatch.List(ctx, db, customerbatch.ListInput{OriginKind: "import", Limit: 50}); !errors.Is(err, customerbatch.ErrInvalid) {
		t.Fatalf("partial exact origin was not rejected: %v", err)
	}
	verifyReviewSubmission(t, ctx, db)
	verifyCampaignQueue(t, ctx, db)
	verifyABRun(t, ctx, db, aOnly)
	verifyManualCampaign(t, ctx, db)
	verifyConsentEvidence(t, ctx, db)
}

func verifyReviewSubmission(t *testing.T, ctx context.Context, db gdb.DB) {
	t.Helper()
	queueSize, err := db.GetCount(ctx, "SELECT COUNT(*) FROM recipient_info")
	if err != nil {
		t.Fatal(err)
	}
	in := ReviewInput{BatchID: 1, CompanyIDs: []int64{2, 1}, IdempotencyKey: "0e8b342f-b63f-47fc-a52c-4cabd17415d1"}
	if _, err := SubmitReview(ctx, db, 0, in); !errors.Is(err, customerbatch.ErrInvalid) {
		t.Fatalf("missing review actor: %v", err)
	}
	forged := in
	forged.CompanyIDs = []int64{1, 7}
	if _, err := SubmitReview(ctx, db, 9, forged); !errors.Is(err, customerbatch.ErrInvalid) {
		t.Fatalf("submission admitted outside member: %v", err)
	}
	type attempt struct {
		review Review
		err    error
	}
	attempts := make(chan attempt, 2)
	for i := 0; i < 2; i++ {
		go func() {
			review, err := SubmitReview(ctx, db, 9, in)
			attempts <- attempt{review, err}
		}()
	}
	first, second := <-attempts, <-attempts
	review := first.review
	if first.err != nil || second.err != nil || review.ID <= 0 || review.CreatedBy != 9 ||
		review.Status != "pending_review" || review.RecipientCount != 1 || len(review.Snapshot.Rows) != 1 ||
		review.Snapshot.Rows[0].Status != StatusAlreadySent || !reflect.DeepEqual(review, second.review) {
		t.Fatalf("concurrent identical submissions got %#v, %#v", first, second)
	}
	if _, err := db.Exec(ctx, "DELETE FROM recipient_info WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM api_mail_logs WHERE status=2"); err != nil {
		t.Fatal(err)
	}
	in.CompanyIDs = []int64{1, 2}
	replayed, err := SubmitReview(ctx, db, 9, in)
	if err != nil || !reflect.DeepEqual(replayed, review) {
		t.Fatalf("reordered selection did not replay original immutable snapshot: %#v, %v", replayed, err)
	}
	in.CompanyIDs = []int64{1, 3}
	if _, err := SubmitReview(ctx, db, 9, in); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("key accepted with a different selection: %v", err)
	}
	page, err := ListReviews(ctx, db, 1)
	if err != nil || len(page.List) != 1 || page.List[0] != review.ReviewSummary {
		t.Fatalf("review list got %#v, %v", page, err)
	}
	other, err := ListReviews(ctx, db, 2)
	if err != nil || len(other.List) != 0 {
		t.Fatalf("another batch listed a review: %#v, %v", other, err)
	}
	saved, err := GetReview(ctx, db, 9, review.ID)
	if err != nil || !reflect.DeepEqual(saved, review) {
		t.Fatalf("review detail got %#v, %v", saved, err)
	}
	if _, err := GetReview(ctx, db, 9, review.ID+100); !errors.Is(err, ErrReviewNotFound) {
		t.Fatalf("review detail missing: %v", err)
	}
	queued, err := db.GetCount(ctx, "SELECT COUNT(*) FROM recipient_info")
	if err != nil || queued != queueSize-1 {
		t.Fatalf("review unexpectedly altered the mail queue: %d, %v", queued, err)
	}
}
