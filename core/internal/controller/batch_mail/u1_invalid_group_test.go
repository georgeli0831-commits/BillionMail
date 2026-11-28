package batch_mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/public"
)

func TestU1InvalidGroupPostgres(t *testing.T) {
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL fixture")
	}
	t.Setenv("U1_INVALID_GROUP_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestU1InvalidGroupFixture$", "-test.v", "-test.timeout=45s")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v\n%s", err, output)
	}
	t.Logf("%s", output)
}

func TestU1InvalidGroupFixture(t *testing.T) {
	if os.Getenv("U1_INVALID_GROUP_FIXTURE") != "true" {
		t.Skip("subprocess-only fixture")
	}
	f := newU1SubmissionFixture(t)
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	execSQL := func(sql string, args ...interface{}) {
		t.Helper()
		if _, err := f.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...interface{}) int {
		t.Helper()
		value, err := f.db.GetCount(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	addGroup := func(group int, emails ...string) {
		t.Helper()
		execSQL(`INSERT INTO bm_contact_groups(id,name) VALUES (?,?)`, group, fmt.Sprintf("invalid-group-%d", group))
		for _, email := range emails {
			execSQL(`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES (?,?,1,1,0)`, email, group)
		}
	}
	campaign := func(group int) map[string]interface{} {
		return map[string]interface{}{"addresser": "sender@example.invalid", "subject": "Synthetic invalid-group filtering", "template_id": 1, "group_id": group, "start_time": 1}
	}
	success := func(t *testing.T, response map[string]interface{}, skipped int, recipients int) int {
		t.Helper()
		if response["success"] != true {
			t.Fatalf("expected usable group: %+v", response)
		}
		data := response["data"].(map[string]interface{})
		if data["skipped_count"] != float64(skipped) {
			t.Fatalf("skipped count want%d: %+v", skipped, response)
		}
		id := int(data["id"].(float64))
		if count(`SELECT COUNT(*) FROM recipient_info WHERE task_id=?`, id) != recipients || count(`SELECT COUNT(*) FROM email_tasks WHERE id=? AND recipient_count=?`, id, recipients) != 1 {
			t.Fatalf("wrong queued/task count: %+v", response)
		}
		return id
	}
	execSQL(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('domain','blocked.invalid','synthetic','fixture',0,0,'fixture')`)
	invalid := []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>", "local@localhost"}
	t.Run("mixed_keeps_bytes_counts_only_invalid_and_preserves_contacts", func(t *testing.T) {
		kept := "KeptCase@Example.invalid"
		addGroup(10, append([]string{kept, "abnormal@example.invalid", "stop@blocked.invalid"}, invalid...)...)
		execSQL(`INSERT INTO abnormal_recipient(recipient,count) VALUES ('abnormal@example.invalid',3)`)
		response := f.call("/batch_mail/task/create", campaign(10))
		id := success(t, response, len(invalid), 1)
		if !strings.Contains(fmt.Sprint(response["msg"]), "4") || count(`SELECT COUNT(*) FROM recipient_info WHERE task_id=? AND recipient=?`, id, kept) != 1 {
			t.Fatalf("missing skip message or original bytes: %+v", response)
		}
		if count(`SELECT COUNT(*) FROM bm_contacts WHERE group_id=10`) != 7 || count(`SELECT COUNT(*) FROM okwhip_suppressions`) != 1 {
			t.Fatal("filter rewrote contacts or added suppression")
		}
	})
	t.Run("valid_group_reports_zero", func(t *testing.T) {
		addGroup(11, "valid@example.invalid")
		success(t, f.call("/batch_mail/task/create", campaign(11)), 0, 1)
	})
	t.Run("all_invalid_rolls_back", func(t *testing.T) {
		addGroup(12, invalid...)
		before := count(`SELECT COUNT(*) FROM email_tasks`)
		response := f.call("/batch_mail/task/create", campaign(12))
		if response["success"] != false || response["code"] != float64(1003) || strings.TrimSpace(fmt.Sprint(response["msg"])) == "" || count(`SELECT COUNT(*) FROM email_tasks`) != before {
			t.Fatalf("invalid-only task escaped: %+v", response)
		}
	})
	t.Run("tag_selection_counts_only_selected_invalid_rows", func(t *testing.T) {
		addGroup(13, "tagged@example.invalid", "bad@@example.invalid", "not-selected@@example.invalid")
		execSQL(`CREATE TABLE bm_contact_tags(contact_id INT,tag_id INT)`)
		execSQL(`INSERT INTO bm_contact_tags SELECT id,7 FROM bm_contacts WHERE group_id=13 AND email<>'not-selected@@example.invalid'`)
		body := campaign(13)
		body["tag_ids"], body["tag_logic"] = []int{7}, "AND"
		success(t, f.call("/batch_mail/task/create", body), 1, 1)
	})
	t.Run("policy_fault_is_not_an_invalid_skip", func(t *testing.T) {
		before := count(`SELECT COUNT(*) FROM email_tasks`)
		execSQL(`ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions`)
		response := f.call("/batch_mail/task/create", campaign(10))
		execSQL(`ALTER TABLE unavailable_suppressions RENAME TO okwhip_suppressions`)
		if response["code"] != float64(1005) || response["success"] != false || count(`SELECT COUNT(*) FROM email_tasks`) != before {
			t.Fatalf("policy fault was skipped/committed: %+v", response)
		}
	})
	t.Run("real_chinese_success_message", func(t *testing.T) {
		raw, err := os.ReadFile("../../../languages/zh/server.json")
		if err != nil {
			t.Fatal(err)
		}
		var pack map[string]string
		if err = json.Unmarshal(raw, &pack); err != nil {
			t.Fatal(err)
		}
		public.SetCache(public.ROOT_PATH+"/languages/zh/server.json", pack, 0)
		public.SetCache("language", "zh", 0)
		defer public.SetCache("language", "en", 0)
		response := f.call("/batch_mail/task/create", campaign(13))
		success(t, response, 2, 1)
		if !strings.Contains(fmt.Sprint(response["msg"]), "已跳过 2 个无效邮箱地址") {
			t.Fatalf("missing Chinese skip notice: %+v", response)
		}
	})
	t.Run("off_invalid_group_keeps_explicit_language_response", func(t *testing.T) {
		t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
		addGroup(14, "bad@@example.invalid", "local@localhost")
		before := count(`SELECT COUNT(*) FROM email_tasks`)
		for _, language := range []string{"en", "zh"} {
			t.Run(language, func(t *testing.T) {
				raw, err := os.ReadFile("../../../languages/" + language + "/server.json")
				if err != nil {
					t.Fatal(err)
				}
				var pack map[string]string
				if err = json.Unmarshal(raw, &pack); err != nil {
					t.Fatal(err)
				}
				public.SetCache(public.ROOT_PATH+"/languages/"+language+"/server.json", pack, 0)
				response := f.call("/batch_mail/task/create?lang="+language, campaign(14))
				want := map[string]interface{}{"success": false, "code": float64(500),
					"msg": "No valid contacts found after filtering", "data": nil}
				if !reflect.DeepEqual(response, want) || count(`SELECT COUNT(*) FROM email_tasks`) != before {
					t.Fatalf("off %s response changed: got%+v want%+v", language, response, want)
				}
			})
		}
	})
	t.Run("off_retains_original_response_shape_without_policy_table", func(t *testing.T) {
		t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
		execSQL(`ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions`)
		response := f.call("/batch_mail/task/create", campaign(11))
		if response["success"] != true {
			t.Fatalf("off requires policy: %+v", response)
		}
		data := response["data"].(map[string]interface{})
		if len(data) != 1 || data["id"] == nil || response["msg"] != "Task created successfully" {
			t.Fatalf("off response changed: %+v", response)
		}
	})
}
