package batch_mail_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestU1TemplatePostgres(t *testing.T) {
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("U1_TEMPLATE_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestU1TemplateFixture$", "-test.v")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Logf("%s", output)
}
func TestU1TemplateFixture(t *testing.T) {
	if os.Getenv("U1_TEMPLATE_FIXTURE") != "true" {
		t.Skip("subprocess only")
	}
	fixture := newU1SubmissionFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	ctx := context.Background()
	if _, err := fixture.db.Exec(ctx, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','blocked.invalid','synthetic','fixture',0,0,'fixture')`); err != nil {
		t.Fatal(err)
	}
	request := map[string]interface{}{"addresser": "sender@example.invalid", "recipient": "person@sub.blocked.invalid", "subject": "synthetic", "template_id": 1}
	blocked := fixture.call("/batch_mail/task/send_test", request)
	if blocked["code"] != float64(1003) {
		t.Fatalf("template test was not blocked: %+v", blocked)
	}
	for _, invalid := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
		request["recipient"] = invalid
		result := fixture.call("/batch_mail/task/send_test", request)
		if result["code"] != float64(1003) {
			t.Fatalf("invalid template test recipient: %+v", result)
		}
	}
	request["recipient"] = "person@sub.blocked.invalid"
	if _, err := fixture.db.Exec(ctx, `ALTER TABLE okwhip_suppressions RENAME TO unavailable`); err != nil {
		t.Fatal(err)
	}
	unavailable := fixture.call("/batch_mail/task/send_test", request)
	if unavailable["code"] != float64(1005) {
		t.Fatalf("template lookup failure: %+v", unavailable)
	}
	for _, table := range []string{"api_mail_logs", "bm_contacts"} {
		count, err := fixture.db.GetCount(ctx, "SELECT COUNT(*) FROM "+table)
		if err != nil || count != 0 {
			t.Fatalf("template path wrote %s: %d %v", table, count, err)
		}
	}
}
