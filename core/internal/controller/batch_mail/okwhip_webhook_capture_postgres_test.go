package batch_mail

import (
	"context"
	"os"
	"testing"

	v1 "billionmail-core/api/batch_mail/v1"
	contactv1 "billionmail-core/api/contact/v1"
	contactcontroller "billionmail-core/internal/controller/contact"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/contact"
	"billionmail-core/internal/service/okwhip/webhook"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func TestBM2ApplicationCaptureFixture(t *testing.T) {
	if os.Getenv("BM2_APP_FIXTURE") != "true" {
		t.Skip("subprocess-only ORM fixture")
	}
	db := bm2ApplicationFixture(t)
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	exec := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, args ...interface{}) int {
		t.Helper()
		n, err := db.GetCount(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	add := func(email string, group int) int {
		t.Helper()
		row, err := db.GetOne(ctx, `INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES (?,?,1,1,0) RETURNING id`, email, group)
		if err != nil {
			t.Fatal(err)
		}
		return row["id"].Int()
	}
	assertSources := func(email string, want int) {
		t.Helper()
		if n := count(`SELECT COUNT(*) FROM okwhip_webhook_source WHERE recipient=?`, email); n != want {
			t.Fatalf("%s sources=%d want=%d", email, n, want)
		}
	}
	token := func(email string, group int) string {
		t.Helper()
		jwt, err := batch_mail.GenerateUnsubscribeJWT(email, 999, 42, group)
		if err != nil {
			t.Fatal(err)
		}
		return jwt
	}
	c := NewV1()
	// Actual public controllers, repeated click and resubscribe generation.
	add("public@example.invalid", 1)
	jwt := token("public@example.invalid", 1)
	for i := 0; i < 2; i++ {
		res, err := c.Unsubscribe(ctx, &v1.UnsubscribeReq{Jwt: jwt, GroupId: []int{1}})
		if err != nil || !res.Success {
			t.Fatalf("public unsubscribe: %+v %v", res, err)
		}
	}
	assertSources("public@example.invalid", 2)
	exec(`UPDATE bm_contacts SET active=1 WHERE email='public@example.invalid'`)
	res, err := c.UnsubscribeNew(ctx, &v1.UnsubscribeNewReq{Jwt: jwt})
	if err != nil || !res.Success {
		t.Fatalf("new unsubscribe: %+v %v", res, err)
	}
	assertSources("public@example.invalid", 4)
	if n := count(`SELECT COUNT(DISTINCT transition) FROM okwhip_webhook_source WHERE recipient='public@example.invalid'`); n != 2 {
		t.Fatalf("generations=%d", n)
	}
	if n := count(`SELECT COUNT(DISTINCT api_template_id) FROM okwhip_webhook_source WHERE recipient='public@example.invalid'`); n != 2 {
		t.Fatalf("template fanout=%d", n)
	}
	// An actual unmatched group transition has no event; deterministic API group does.
	add("no-api@example.invalid", 2)
	_, _ = c.Unsubscribe(ctx, &v1.UnsubscribeReq{Jwt: token("no-api@example.invalid", 2), GroupId: []int{2}})
	assertSources("no-api@example.invalid", 0)
	add("automatic@example.invalid", 3)
	_, _ = c.Unsubscribe(ctx, &v1.UnsubscribeReq{Jwt: token("automatic@example.invalid", 3), GroupId: []int{3}})
	assertSources("automatic@example.invalid", 1)
	// Both admin editors and CSV/TXT overwrite service use the same capture boundary.
	id := add("admin@example.invalid", 1)
	admin := contactcontroller.NewV1()
	edited, err := admin.EditContactsNDP(ctx, &contactv1.EditContactsNDPReq{Id: id, Active: 0, Status: 1})
	if err != nil || !edited.Success {
		t.Fatalf("admin: %+v %v", edited, err)
	}
	assertSources("admin@example.invalid", 2)
	edited, err = admin.EditContactsNDP(ctx, &contactv1.EditContactsNDPReq{Id: id, Active: 1, Status: 1})
	if err != nil || !edited.Success {
		t.Fatal(err)
	}
	legacy, err := admin.EditContacts(ctx, &contactv1.EditContactsReq{Emails: "admin@example.invalid", GroupIds: []int{1}, Active: 0})
	if err != nil || !legacy.Success {
		t.Fatalf("legacy admin: %+v %v", legacy, err)
	}
	assertSources("admin@example.invalid", 4)
	if n := count(`SELECT COUNT(*) FROM bm_contacts WHERE id=?`, id); n != 1 {
		t.Fatal("enabled relation edit lost contact generation identity")
	}
	add("import@example.invalid", 1)
	for _, active := range []int{0, 0, 1, 0} {
		_, err := contact.BatchCreateContactsWithOverwrite(ctx, []*entity.Contact{{Email: "import@example.invalid", GroupId: 1, Active: active, Status: 1}})
		if err != nil {
			t.Fatal(err)
		}
	}
	assertSources("import@example.invalid", 4)
	// Capture failure is a failed mutation, with no false successful public response.
	add("rollback@example.invalid", 1)
	exec(`ALTER TABLE okwhip_webhook_source RENAME TO bm2_unavailable_source`)
	failed, err := c.Unsubscribe(ctx, &v1.UnsubscribeReq{Jwt: token("rollback@example.invalid", 1), GroupId: []int{1}})
	if failed.Success || count(`SELECT COUNT(*) FROM bm_contacts WHERE email='rollback@example.invalid' AND active=1`) != 1 {
		t.Fatalf("failed capture mutated: %+v %v", failed, err)
	}
	exec(`ALTER TABLE bm2_unavailable_source RENAME TO okwhip_webhook_source`)
	// Legacy queue snapshots work without the optional BM1 external_id column.
	if err := webhook.QueueAPILogs(ctx, db, []g.Map{{"api_id": 10, "recipient": "queue@example.invalid", "message_id": "queue-id@example.invalid", "status": 0, "attribs": g.Map{}}}); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs WHERE recipient='queue@example.invalid' AND group_id=1 AND external_id IS NULL`); n != 1 {
		t.Fatalf("legacy queue refs=%d", n)
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := webhook.SnapshotAPIDeletionTx(ctx, tx, 10); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM api_mail_logs WHERE api_id=10`); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM api_templates WHERE id=10`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs WHERE recipient='queue@example.invalid'`); n != 1 {
		t.Fatal("delete destroyed captured reference")
	}
	// Literal-off runs old public mutation even when all BM2 tables are unavailable.
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	add("off@example.invalid", 1)
	exec(`ALTER TABLE okwhip_webhook_source RENAME TO bm2_unavailable_source`)
	off, err := c.Unsubscribe(ctx, &v1.UnsubscribeReq{Jwt: token("off@example.invalid", 1), GroupId: []int{1}})
	if err != nil || !off.Success {
		t.Fatalf("off path: %+v %v", off, err)
	}
	if n := count(`SELECT COUNT(*) FROM bm2_unavailable_source WHERE recipient='off@example.invalid'`); n != 0 {
		t.Fatal("off path captured a source")
	}
}
