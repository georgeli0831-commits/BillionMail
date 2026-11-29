package batch_mail_test

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestUMStatsQueryFaultsPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("UM_STATS_FAULT_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUMStatsQueryFaultFixture$", "-test.v")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Logf("%s", output)
}

func TestUMStatsQueryFaultFixture(t *testing.T) {
	if os.Getenv("UM_STATS_FAULT_FIXTURE") != "true" {
		t.Skip("subprocess only")
	}
	f := newUMStatsFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	principal := authz.Principal{Channel: "mcp", AccountID: 2, ClientID: "synthetic-mcp", TokenID: 2, Scopes: []string{"get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"}}
	app := console.New(f.db)
	for _, test := range []struct{ name, tool, table string }{
		{"task aggregate", "task", "mailstat_send_mails"},
		{"task opened", "task", "mailstat_opened"},
		{"task clicked", "task", "mailstat_clicked"},
		{"api templates", "api", "api_templates"},
		{"api aggregate", "api", "mailstat_send_mails"},
		{"api opened", "api", "mailstat_opened"},
		{"api clicked", "api", "mailstat_clicked"},
		{"task identity", "count", "email_tasks"},
		{"task sent rows", "count", "recipient_info"},
		{"task suppressed rows", "count", "okwhip_suppressed_dispatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f.exec(t, "ALTER TABLE "+test.table+" RENAME TO um_fault_relation")
			t.Cleanup(func() { f.exec(t, "ALTER TABLE um_fault_relation RENAME TO "+test.table) })
			for _, enabled := range []string{"true", "false"} {
				if enabled == "false" && test.table == "okwhip_suppressed_dispatch" {
					continue // U1-off deliberately does not query its dispatch table.
				}
				t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", enabled)
				t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", enabled)
				var result map[string]interface{}
				if err := json.Unmarshal(f.request(t, umStatsPaths[test.tool]+"&lang=en"), &result); err != nil {
					t.Fatal(err)
				}
				if result["success"] != false || result["code"] != float64(500) || result["msg"] == "" {
					t.Errorf("UI query failure became successful statistics flags=%s: %+v", enabled, result)
				}
			}
			t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
			t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
			var err error
			switch test.tool {
			case "task":
				_, err = app.TaskOverview(context.Background(), principal, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200})
			case "api":
				_, err = app.APIOverviewStats(context.Background(), principal, &v1.ApiOverviewStatsReq{StartTime: 100, EndTime: 200})
			case "count":
				_, err = app.TaskSendCountSummary(context.Background(), principal, &v1.GetTaskSendCountReq{TaskId: 7, StartTime: 100, EndTime: 200})
			}
			if err == nil {
				t.Error("MCP application query failure became a successful/zero result")
			}
		})
	}
}
