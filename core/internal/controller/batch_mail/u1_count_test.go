package batch_mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	batchcontroller "billionmail-core/internal/controller/batch_mail"
	"billionmail-core/internal/service/middlewares"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestU1SuppressedCountPostgres(t *testing.T) {
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("U1_COUNT_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestU1SuppressedCountFixture$", "-test.v")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Logf("%s", output)
}
func TestU1SuppressedCountFixture(t *testing.T) {
	if os.Getenv("U1_COUNT_FIXTURE") != "true" {
		t.Skip("subprocess only")
	}
	fixture := newU1SubmissionFixture(t)
	ctx := context.Background()
	queries := []string{
		`CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INT)`,
		`CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT,status INT)`,
		`CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`,
		`INSERT INTO account VALUES (1,1)`, `INSERT INTO role VALUES (1,'admin',1)`, `INSERT INTO account_role VALUES (1,1)`,
		`ALTER TABLE email_tasks ADD COLUMN sends_count INT DEFAULT 0,ADD COLUMN delivered_count INT DEFAULT 0,ADD COLUMN bounced_count INT DEFAULT 0,ADD COLUMN deferred_count INT DEFAULT 0,ADD COLUMN stats_update_time INT DEFAULT 0`,
		`INSERT INTO email_tasks(id,task_name,recipient_count,task_process,group_id) VALUES(1,'synthetic',4,1,0),(2,'all-suppressed',1,2,0)`,
		`INSERT INTO recipient_info(task_id,recipient,is_sent,sent_time,message_id) VALUES(1,'sent@example.invalid',1,120,'synthetic'),(1,'blocked@example.invalid',3,0,''),(1,'old@example.invalid',3,0,''),(1,'pending@example.invalid',0,0,''),(2,'all-stopped@example.invalid',3,0,'')`,
		`INSERT INTO okwhip_suppressed_dispatch(kind,item_id,recipient,suppression_key,created_at) VALUES('campaign',2,'blocked@example.invalid','domain:example.invalid',120),('campaign',3,'old@example.invalid','domain:example.invalid',20),('campaign',5,'all-stopped@example.invalid','domain:example.invalid',120)`,
	}
	for _, query := range queries {
		if _, err := fixture.db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	server := g.Server(fmt.Sprintf("u1-count-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(func(r *ghttp.Request) {
			r.SetCtxVar("accountId", int64(1))
			r.SetCtxVar("roles", []string{"admin"})
			r.Middleware.Next()
		}, middlewares.HandleApiResponse)
		group.Bind(batchcontroller.NewV1())
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Shutdown() })
	client := http.Client{Timeout: 5 * time.Second}
	get := func() map[string]interface{} {
		response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/batch_mail/task/send_count?task_id=1&start_time=100&end_time=200", server.GetListenedPort()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result map[string]interface{}
		if err = json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result["success"] != true {
			t.Fatalf("count failed %+v", result)
		}
		return result["data"].(map[string]interface{})
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	on := get()
	if on["suppressed_count"] != float64(1) || on["total_sent"] != float64(1) {
		t.Fatalf("counts mixed: %+v", on)
	}
	listResponse, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/batch_mail/task/list?page=1&page_size=10&status=-1", server.GetListenedPort()))
	if err != nil {
		t.Fatal(err)
	}
	var listed map[string]interface{}
	if err = json.NewDecoder(listResponse.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	listResponse.Body.Close()
	if listed["success"] != true {
		t.Fatalf("task list failed: %+v", listed)
	}
	found := false
	for _, item := range listed["data"].(map[string]interface{})["list"].([]interface{}) {
		detail := item.(map[string]interface{})
		if detail["id"] == float64(2) {
			found = true
			if detail["suppressed_count"] != float64(1) || detail["sent_count"] != float64(0) || detail["success_count"] != float64(0) || detail["error_count"] != float64(0) || detail["unsent_count"] != float64(0) || detail["progress"] != float64(100) || detail["task_process"] != float64(2) {
				t.Fatalf("all-suppressed progress mixed with SMTP: %+v", detail)
			}
		}
	}
	if !found {
		t.Fatal("all-suppressed task not listed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	if _, err := fixture.db.Exec(ctx, `DROP TABLE okwhip_suppressed_dispatch`); err != nil {
		t.Fatal(err)
	}
	off := get()
	offListResponse, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/batch_mail/task/list?page=1&page_size=10&status=-1", server.GetListenedPort()))
	if err != nil {
		t.Fatal(err)
	}
	var offListed map[string]interface{}
	if err = json.NewDecoder(offListResponse.Body).Decode(&offListed); err != nil {
		t.Fatal(err)
	}
	offListResponse.Body.Close()
	for _, item := range offListed["data"].(map[string]interface{})["list"].([]interface{}) {
		detail := item.(map[string]interface{})
		if _, exists := detail["suppressed_count"]; exists {
			t.Fatal("off task-list response changed")
		}
	}
	if _, exists := off["suppressed_count"]; exists || off["total_sent"] != float64(1) {
		t.Fatalf("off response changed: %+v", off)
	}
}
