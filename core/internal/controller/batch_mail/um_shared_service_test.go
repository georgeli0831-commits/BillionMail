package batch_mail_test

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestUMSharedConsolePostgres(t *testing.T) {
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("UM_SHARED_CONSOLE_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUMSharedConsoleFixture$", "-test.v")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Logf("%s", output)
}

func TestUMSharedConsoleFixture(t *testing.T) {
	if os.Getenv("UM_SHARED_CONSOLE_FIXTURE") != "true" {
		t.Skip("subprocess only")
	}
	f := newUMStatsFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	ctx := context.Background()
	app := console.New(f.db)
	owner := authz.Principal{Channel: "ui", AccountID: 1}
	readonly := authz.Principal{Channel: "ui", AccountID: 3}
	agent := authz.Principal{Channel: "mcp", AccountID: 2, ClientID: "synthetic-mcp", TokenID: 2, Scopes: []string{"suppression_check", "suppression_add", "get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"}}
	for _, principal := range []authz.Principal{readonly, agent} {
		want, err := app.TaskOverview(ctx, owner, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200})
		if err != nil {
			t.Fatal(err)
		}
		got, err := app.TaskOverview(ctx, principal, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200})
		if err != nil || !reflect.DeepEqual(got.Data, want.Data) || got.Data.Sends != 4 {
			t.Fatalf("shared task stats differ %+v %v", got, err)
		}
		wantAPI, err := app.APIOverviewStats(ctx, owner, &v1.ApiOverviewStatsReq{StartTime: 100, EndTime: 200})
		if err != nil {
			t.Fatal(err)
		}
		gotAPI, err := app.APIOverviewStats(ctx, principal, &v1.ApiOverviewStatsReq{StartTime: 100, EndTime: 200})
		if err != nil || !reflect.DeepEqual(gotAPI.Data, wantAPI.Data) || gotAPI.Data.TotalSend != 1 {
			t.Fatalf("shared api stats differ %+v %v", gotAPI, err)
		}
	}
	full, err := app.TaskSendCount(ctx, owner, &v1.GetTaskSendCountReq{TaskId: 7, StartTime: 100, EndTime: 200})
	if err != nil || !full.Success {
		t.Fatalf("UI count %+v %v", full, err)
	}
	summary, err := app.TaskSendCountSummary(ctx, agent, &v1.GetTaskSendCountReq{TaskId: 7, StartTime: 100, EndTime: 200})
	if err != nil || summary.TotalSent != full.Data.TotalSent || summary.TotalSent != 3 || summary.MaxPerMinute != 2 || summary.AvgPerMinute != 1.5 || summary.SuppressedCount == nil || *summary.SuppressedCount != 1 {
		t.Fatalf("shared summary differs %+v %v", summary, err)
	}
	raw, _ := json.Marshal(summary)
	if strings.Contains(string(raw), "minute_details") {
		t.Fatal("MCP summary leaked minute rows")
	}
	input := suppression.Input{Kind: "email", Value: "ui-request@example.invalid", Reason: "synthetic stop", Source: "admin_ui"}
	first, err := app.AddSuppression(ctx, owner, input, "um-ui-add", nil)
	if err != nil || first.CreatedBy != "1" {
		t.Fatalf("original UI add changed %+v %v", first, err)
	}
	for _, principal := range []authz.Principal{owner, agent} {
		check, err := app.CheckSuppression(ctx, principal, input.Value)
		if err != nil || !check.Suppressed || check.Entry.ID != first.ID {
			t.Fatalf("cross-channel readback differs %+v %v", check, err)
		}
	}
	f.exec(t, `CREATE TABLE um_console_completion(id BIGSERIAL PRIMARY KEY,policy_id BIGINT)`)
	hook := func(ctx context.Context, tx gdb.TX, result suppression.Result) error {
		_, err := tx.Exec(`INSERT INTO um_console_completion(policy_id) VALUES (?)`, result.Entries[0].ID)
		return err
	}
	input.Value, input.Source = "agent-request@example.invalid", "public"
	if _, err := app.AddSuppression(ctx, agent, input, "um-no-audit", nil); err == nil {
		t.Fatal("MCP add without completion audit was accepted")
	}
	added, err := app.AddSuppression(ctx, agent, input, "um-agent-add", hook)
	if err != nil || added.CreatedBy != "agent:synthetic-mcp" || added.Source != "agent:synthetic-mcp" {
		t.Fatalf("MCP trusted source/actor not applied %+v %v", added, err)
	}
	input.Source = "admin_ui" // Caller-supplied source cannot alter an MCP retry.
	retry, err := app.AddSuppression(ctx, agent, input, "um-agent-add", hook)
	if err != nil || retry != added {
		t.Fatalf("MCP retry changed after an untrusted source value: %+v %v", retry, err)
	}
	input.Value = "ui-request@example.invalid"
	existing, err := app.AddSuppression(ctx, agent, input, "um-agent-existing", hook)
	if err != nil || existing != first {
		t.Fatalf("cross-channel add rewrote original provenance: %+v %v", existing, err)
	}
	if _, err = app.AddSuppression(ctx, readonly, input, "um-readonly-add", nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatalf("readonly add not denied: %v", err)
	}
	if _, err = app.RemoveSuppression(ctx, agent, added.ID, true, "um-agent-remove"); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatalf("MCP remove not denied: %v", err)
	}
	if _, err = app.ListSuppressions(ctx, agent, "", 50, 0); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatalf("MCP list not denied: %v", err)
	}
	if _, err = app.ImportSuppressions(ctx, agent, nil, "um-agent-import"); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatalf("MCP import not denied: %v", err)
	}
	checkUMStatsCancellation(t, f, app, agent)
	f.empty(t)
	zero, err := app.TaskOverview(ctx, agent, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200})
	if err != nil || zero.Data.Sends != 0 || zero.Data.Opened != 0 {
		t.Fatalf("true zero rejected %+v %v", zero, err)
	}
	zeroAPI, err := app.APIOverviewStats(ctx, agent, &v1.ApiOverviewStatsReq{StartTime: 100, EndTime: 200})
	if err != nil || zeroAPI.Data.TotalSend != 0 {
		t.Fatalf("true API zero rejected %+v %v", zeroAPI, err)
	}
	zeroCount, err := app.TaskSendCountSummary(ctx, agent, &v1.GetTaskSendCountReq{TaskId: 7, StartTime: 100, EndTime: 200})
	if err != nil || zeroCount.TotalSent != 0 || zeroCount.SuppressedCount == nil || *zeroCount.SuppressedCount != 0 {
		t.Fatalf("true task-count zero rejected %+v %v", zeroCount, err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	if _, err = app.CheckSuppression(ctx, agent, "unknown@example.invalid"); err == nil {
		t.Fatalf("disabled policy became unsuppressed: %v", err)
	}
}
