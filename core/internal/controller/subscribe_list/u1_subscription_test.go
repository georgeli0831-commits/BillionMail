package subscribe_list

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	v1 "billionmail-core/api/subscribe_list/v1"
	"billionmail-core/internal/service/okwhip/suppression"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func subscriptionDB(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_subscribe_%d", time.Now().UnixNano())
	ctx := context.Background()
	if _, err = admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() { db.Close(ctx); admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`); admin.Close(ctx) })
	ddl := append(suppression.SchemaStatements(), `CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`, `INSERT INTO bm_options VALUES('subscribe_confirm_jwt_secret','synthetic-u1-subscription-secret')`, `CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,status INT,active INT DEFAULT 1,attribs JSONB,create_time INT DEFAULT 0)`)
	for _, query := range ddl {
		if _, err = db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func TestU1SubscriptionGuards(t *testing.T) {
	db := subscriptionDB(t)
	ctx := context.Background()
	exec := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','blocked.invalid','synthetic','fixture',0,0,'fixture')`)
	email := "person@sub.blocked.invalid"
	submit, err := (&ControllerV1{}).SubscribeSubmit(ctx, &v1.SubscribeSubmitReq{Email: email, Token: "synthetic"})
	if err != nil || submit.Code != 1003 {
		t.Fatalf("submit: %+v %v", submit, err)
	}
	token := GenerateConfirmToken(email, "synthetic")
	confirm, err := (&ControllerV1{}).SubscribeConfirm(ctx, &v1.SubscribeConfirmReq{Token: token})
	if err != nil || confirm.Code != 1003 {
		t.Fatalf("confirm: %+v %v", confirm, err)
	}
	for _, subject := range []string{"Confirmation", "Welcome"} {
		if err := SendSubscriptionMail(ctx, "fixture", email, subject, ""); !suppression.IsSuppressed(err) {
			t.Fatalf("%s was not stopped before sender setup: %v", subject, err)
		}
	}
	for _, invalid := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
		result, err := (&ControllerV1{}).SubscribeSubmit(ctx, &v1.SubscribeSubmitReq{Email: invalid, Token: "synthetic"})
		if err != nil || result.Code != 1003 {
			t.Fatalf("invalid subscription submit: %+v %v", result, err)
		}
		confirmation, err := (&ControllerV1{}).SubscribeConfirm(ctx, &v1.SubscribeConfirmReq{Token: GenerateConfirmToken(invalid, "synthetic")})
		if err != nil || confirmation.Code != 1003 {
			t.Fatalf("invalid subscription confirm: %+v %v", confirmation, err)
		}
		if err := SendSubscriptionMail(ctx, "fixture", invalid, "Welcome", ""); !suppression.IsRecipientError(err) {
			t.Fatalf("invalid subscription wrapper: %v", err)
		}
		if err := addOrUpdateContact(invalid, 1, nil, 1); !suppression.IsRecipientError(err) {
			t.Fatalf("invalid subscription contact: %v", err)
		}
	}
	if err := addOrUpdateContact(email, 1, nil, 1); !suppression.IsSuppressed(err) {
		t.Fatalf("contact creation allowed: %v", err)
	}
	count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM bm_contacts`)
	if err != nil || count != 0 {
		t.Fatal("suppressed subscription created contact")
	}
	exec(`INSERT INTO bm_contacts(email,group_id,status,active) VALUES(?,1,0,0)`, email)
	if err := updateContactStatus(email, 1, 1); !suppression.IsSuppressed(err) {
		t.Fatalf("resubscribe allowed: %v", err)
	}
	row, err := db.GetOne(ctx, `SELECT active,status FROM bm_contacts WHERE email=?`, email)
	if err != nil || row["active"].Int() != 0 || row["status"].Int() != 0 {
		t.Fatal("blocked contact reactivated")
	}
	if err := addOrUpdateContact("allowed@example.invalid", 1, map[string]string{"name": "synthetic"}, 1); err != nil {
		t.Fatalf("allowed contact insert: %v", err)
	}
	exec(`ALTER TABLE okwhip_suppressions RENAME TO unavailable`)
	submit, err = (&ControllerV1{}).SubscribeSubmit(ctx, &v1.SubscribeSubmitReq{Email: "next@example.invalid"})
	if err != nil || submit.Code != 1005 {
		t.Fatalf("submit lookup error: %+v %v", submit, err)
	}
	confirm, err = (&ControllerV1{}).SubscribeConfirm(ctx, &v1.SubscribeConfirmReq{Token: token})
	if err != nil || confirm.Code != 1005 {
		t.Fatalf("confirm lookup error: %+v %v", confirm, err)
	}
	if err := SendSubscriptionMail(ctx, "fixture", email, "Welcome", ""); err == nil || suppression.IsSuppressed(err) {
		t.Fatalf("lookup error did not defer: %v", err)
	}
	if err := addOrUpdateContact("next@example.invalid", 1, nil, 1); err == nil {
		t.Fatal("lookup error created contact")
	}
	count, err = db.GetCount(ctx, `SELECT COUNT(*) FROM bm_contacts WHERE email='next@example.invalid'`)
	if err != nil || count != 0 {
		t.Fatal("lookup failure contact escaped")
	}
}
