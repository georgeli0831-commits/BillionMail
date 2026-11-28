package batch_mail_test

import (
	"context"
	"fmt"
	"os"
	"testing"
)

func TestU1SubmissionFixture(t *testing.T) {
	if os.Getenv("U1_SUBMISSION_FIXTURE") != "true" {
		t.Skip("subprocess-only fixture")
	}
	f := newU1SubmissionFixture(t)
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := f.db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string, args ...interface{}) int {
		t.Helper()
		n, err := f.db.GetCount(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	assertCode := func(got map[string]interface{}, want int) {
		t.Helper()
		if got["code"] != float64(want) {
			t.Fatalf("code want%d got%+v", want, got)
		}
	}
	zeroEmail := func(email string) {
		t.Helper()
		if count(`SELECT COUNT(*) FROM bm_contacts WHERE email=?`, email) != 0 || count(`SELECT COUNT(*) FROM api_mail_logs WHERE recipient=?`, email) != 0 {
			t.Fatalf("blocked email wrote rows: %q", email)
		}
	}
	exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('domain','blocked.invalid','test','synthetic',0,0,'fixture')`)
	for _, mode := range []struct{ bm1, bm2 string }{{"false", "false"}, {"false", "true"}, {"true", "true"}} {
		t.Run(fmt.Sprintf("BM1=%s/BM2=%s", mode.bm1, mode.bm2), func(t *testing.T) {
			t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", mode.bm1)
			t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", mode.bm2)
			blocked := "Mixed@Sub.Blocked.Invalid"
			assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": blocked}), 1003)
			zeroEmail(blocked)
			assertCode(f.call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{blocked}}), 1003)
			zeroEmail(blocked)
			allowed := "  Allowed" + mode.bm1 + mode.bm2 + "@Example.invalid  "
			got := f.call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{blocked, allowed}})
			if got["success"] != true || count(`SELECT COUNT(*) FROM api_mail_logs WHERE recipient=?`, allowed) != 1 {
				t.Fatalf("mixed batch: %+v", got)
			}
			zeroEmail(blocked)
			if mode.bm2 == "true" && count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs WHERE recipient=?`, allowed) != 1 {
				t.Fatal("BM2 snapshot lost exact recipient")
			}
			// Fail after contact insertion, at the actual queue INSERT: no new contact
			// or partial queue/snapshot may escape the enclosing legacy-batch TX.
			exec(`CREATE FUNCTION u1_queue_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.recipient='rollback@example.invalid' THEN RAISE EXCEPTION 'synthetic queue failure'; END IF; RETURN NEW; END $$`)
			exec(`CREATE TRIGGER u1_queue_fail BEFORE INSERT ON api_mail_logs FOR EACH ROW EXECUTE FUNCTION u1_queue_fail()`)
			assertCode(f.call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{"first-rollback@example.invalid", "rollback@example.invalid"}}), 1005)
			zeroEmail("first-rollback@example.invalid")
			zeroEmail("rollback@example.invalid")
			// The single/BM1 path must roll back its contact too.
			assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "rollback@example.invalid", "external_id": "single-rollback"}), 1005)
			zeroEmail("rollback@example.invalid")
			exec(`DROP TRIGGER u1_queue_fail ON api_mail_logs`)
			exec(`DROP FUNCTION u1_queue_fail()`)
		})
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	// Automatic API groups are created only for allowed recipients and are in
	// the same transaction as their contact, queued log and BM2 reference.
	exec(`UPDATE api_templates SET group_id=0 WHERE id=1`)
	groupsBefore := count(`SELECT COUNT(*) FROM bm_contact_groups`)
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "auto@blocked.invalid", "external_id": "auto-blocked"}), 1003)
	if count(`SELECT COUNT(*) FROM bm_contact_groups`) != groupsBefore {
		t.Fatal("blocked auto-group created a row")
	}
	exact := "  KeptCase@Example.invalid  "
	auto := f.call("/batch_mail/api/send", map[string]interface{}{"recipient": exact, "external_id": "auto-allowed"})
	if auto["success"] != true || count(`SELECT COUNT(*) FROM bm_contacts WHERE email=?`, exact) != 1 || count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs WHERE recipient=?`, exact) != 1 {
		t.Fatalf("auto-group/exact attribution: %+v", auto)
	}
	exec(`UPDATE api_templates SET group_id=1 WHERE id=1`)
	// Force a recheck failure after the actual contact INSERT, within the same
	// transaction. Both the contact and the transactional DDL must roll back.
	exec(`CREATE FUNCTION u1_recheck_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.email='recheck@example.invalid' THEN ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions; END IF; RETURN NEW; END $$`)
	exec(`CREATE TRIGGER u1_recheck_fail AFTER INSERT ON bm_contacts FOR EACH ROW EXECUTE FUNCTION u1_recheck_fail()`)
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "recheck@example.invalid", "external_id": "recheck-failure"}), 1005)
	zeroEmail("recheck@example.invalid")
	exec(`DROP TRIGGER u1_recheck_fail ON bm_contacts`)
	exec(`DROP FUNCTION u1_recheck_fail()`)
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "sender@blocked.invalid", "addresser": "missing@example.invalid"}), 1003)
	original := "OriginalCase@Example.invalid"
	first := f.call("/batch_mail/api/send", map[string]interface{}{"recipient": original, "external_id": "now-banned"})
	if first["success"] != true {
		t.Fatalf("first: %+v", first)
	}
	exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email','originalcase@example.invalid','test','synthetic',0,0,'fixture')`)
	again := f.call("/batch_mail/api/send", map[string]interface{}{"recipient": original, "external_id": "now-banned"})
	assertCode(again, 1006)
	if fmt.Sprint(first["data"]) != fmt.Sprint(again["data"]) || count(`SELECT COUNT(*) FROM api_mail_logs WHERE recipient=?`, original) != 1 {
		t.Fatalf("idempotency: %+v %+v", first, again)
	}
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": original, "external_id": "new-banned"}), 1003)
	many := f.call("/okwhip/v1/send_many", map[string]interface{}{"items": []map[string]string{{"recipient": "batch@blocked.invalid", "external_id": "blocked"}, {"recipient": "many@example.invalid", "external_id": "allowed"}}})
	items := many["data"].([]interface{})
	assertCode(items[0].(map[string]interface{}), 1003)
	if items[1].(map[string]interface{})["ok"] != true {
		t.Fatalf("many: %+v", many)
	}
	zeroEmail("batch@blocked.invalid")
	// Every check error fails closed before contacts, including a later legacy
	// batch item; normalization is a permanent input error, never partial acceptance.
	assertCode(f.call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{"lookup-first@example.invalid", "bad@@example.invalid"}}), 1003)
	zeroEmail("lookup-first@example.invalid")
	for index, invalid := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
		assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": invalid, "external_id": fmt.Sprintf("invalid-%d", index)}), 1003)
		zeroEmail(invalid)
		allowed := fmt.Sprintf("rollback-invalid-%d@example.invalid", index)
		assertCode(f.call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{allowed, invalid}}), 1003)
		zeroEmail(allowed)
		zeroEmail(invalid)
		result := f.call("/okwhip/v1/send_many", map[string]interface{}{"items": []map[string]string{{"recipient": invalid, "external_id": fmt.Sprintf("many-invalid-%d", index)}}})
		if items, ok := result["data"].([]interface{}); ok {
			assertCode(items[0].(map[string]interface{}), 1003)
		} else {
			assertCode(result, 1003)
		}
		zeroEmail(invalid)
	}
	exec(`INSERT INTO bm_contact_groups(id,name) VALUES(99,'invalid-campaign')`)
	exec(`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES('用户@example.invalid',99,1,1,0)`)
	beforeInvalidTasks := count(`SELECT COUNT(*) FROM email_tasks`)
	beforeInvalidRecipients := count(`SELECT COUNT(*) FROM recipient_info`)
	assertCode(f.call("/batch_mail/task/create", map[string]interface{}{"addresser": "sender@example.invalid", "subject": "Synthetic invalid", "template_id": 1, "group_id": 99, "start_time": 1}), 1003)
	if count(`SELECT COUNT(*) FROM email_tasks`) != beforeInvalidTasks || count(`SELECT COUNT(*) FROM recipient_info`) != beforeInvalidRecipients {
		t.Fatal("invalid campaign wrote queue/task rows")
	}
	exec(`ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions`)
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": original, "external_id": "now-banned"}), 1006)
	assertCode(f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "lookup-error@example.invalid"}), 1005)
	zeroEmail("lookup-error@example.invalid")
	exec(`ALTER TABLE unavailable_suppressions RENAME TO okwhip_suppressions`)
	// Campaign groups already contain contacts; creation writes neither a task
	// nor recipient row if all are blocked, and counts only allowed queued rows.
	exec(`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES ('campaign@blocked.invalid',2,1,1,0),('mixed@blocked.invalid',3,1,1,0),('campaign@example.invalid',3,1,1,0)`)
	campaign := func(group int) map[string]interface{} {
		return map[string]interface{}{"addresser": "sender@example.invalid", "subject": "Synthetic U1", "template_id": 1, "group_id": group, "start_time": 1}
	}
	before := count(`SELECT COUNT(*) FROM email_tasks`)
	assertCode(f.call("/batch_mail/task/create", campaign(2)), 1003)
	if count(`SELECT COUNT(*) FROM email_tasks`) != before || count(`SELECT COUNT(*) FROM recipient_info`) != 0 {
		t.Fatal("all-blocked campaign committed task")
	}
	good := f.call("/batch_mail/task/create", campaign(3))
	if good["success"] != true {
		t.Fatalf("campaign: %+v", good)
	}
	if count(`SELECT COUNT(*) FROM recipient_info WHERE recipient='campaign@example.invalid'`) != 1 || count(`SELECT COUNT(*) FROM recipient_info WHERE recipient LIKE '%blocked.invalid'`) != 0 {
		t.Fatal("mixed campaign queue incorrect")
	}
	if count(`SELECT COUNT(*) FROM email_tasks WHERE recipient_count=1`) != 1 {
		t.Fatal("campaign count used an out-of-transaction read")
	}
	exec(`ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions`)
	before = count(`SELECT COUNT(*) FROM email_tasks`)
	assertCode(f.call("/batch_mail/task/create", campaign(3)), 1005)
	if count(`SELECT COUNT(*) FROM email_tasks`) != before {
		t.Fatal("lookup failure committed campaign task")
	}
	// Literal-off path needs no suppression table, preserving legacy responses.
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	off := f.call("/batch_mail/api/send", map[string]interface{}{"recipient": "off@blocked.invalid", "external_id": "off-without-u1-table"})
	if off["success"] != true {
		t.Fatalf("off: %+v", off)
	}
}
