package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestManagedMailTestBatchPostgres(t *testing.T) {
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if os.Getenv("BM1_TEST_POSTGRES") != "true" || port == "" {
		t.Skip("explicit isolated PostgreSQL fixture required")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, Name: "bm1_fixture",
		User: "bm1_fixture", Pass: "synthetic-bm1-local-only"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("managed_test_batch_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(ctx)
	})
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	for _, statement := range append(mailprovider.SchemaStatements(), suppression.SchemaStatements()...) {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	batch := validTestBatch()
	key, _, selected, err := prepareTestBatch(5, batch)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("4", 64)
	if blocked, err := registerTestBatch(ctx, db, key, digest, batch.Recipients); err != nil || len(blocked) != 0 {
		t.Fatalf("first confirmation: %v, %v", blocked, err)
	}
	if _, err := registerTestBatch(ctx, db, key, strings.Repeat("5", 64), batch.Recipients); !errors.Is(err, errTestBatchChanged) {
		t.Fatalf("changed confirmation reused a batch: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by)
 VALUES ('email','two@example.invalid','synthetic','synthetic',1,1,'fixture')`); err != nil {
		t.Fatal(err)
	}
	if blocked, err := registerTestBatch(ctx, db, key, digest, batch.Recipients); err != nil || len(blocked) != 1 || blocked[batch.Recipients[1]] == nil {
		t.Fatalf("retry did not re-check real suppression rows: %v, %v", blocked, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at)
 VALUES (?,?,'accepted','local-fake-ao',1,1)`, selected[0].dispatchKey, "<fixture@example.invalid>"); err != nil {
		t.Fatal(err)
	}
	accepted := testBatchReadReceipt(ctx, db, selected[0], v1.TestEmailBatchRecipient{Status: "blocked"})
	unattempted := testBatchReadReceipt(ctx, db, selected[1], v1.TestEmailBatchRecipient{Status: "not_attempted"})
	if accepted.Status != "accepted" || accepted.ProviderID != "local-fake-ao" || unattempted.Status != "not_attempted" {
		t.Fatal(accepted, unattempted)
	}
}
