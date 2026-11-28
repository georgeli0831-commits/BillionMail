package batch_mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/controller/batch_mail"
	okwhipcontroller "billionmail-core/internal/controller/okwhip"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/public"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestBM4IPHTTPPostgres(t *testing.T) {
	if os.Getenv("BM4_TEST_POSTGRES") != "true" {
		t.Skip("set BM4_TEST_POSTGRES=true for the isolated PostgreSQL HTTP fixture")
	}
	// The default ORM is process-cached. Isolate it from the existing BM0.1 fixture.
	t.Setenv("BM4_IP_PG_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBM4IPHTTPPostgresFixture$", "-test.v", "-test.timeout=40s")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("IP HTTP PostgreSQL subprocess: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func TestBM4IPHTTPPostgresFixture(t *testing.T) {
	if os.Getenv("BM4_IP_PG_FIXTURE") != "true" {
		t.Skip("subprocess-only default ORM PostgreSQL fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm4_ip_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		if err := db.Close(ctx); err != nil {
			t.Error(err)
		}
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	execute := func(query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		`CREATE TABLE api_templates(id INT PRIMARY KEY,api_key TEXT,active INT,template_id INT,addresser TEXT,group_id INT)`,
		`INSERT INTO api_templates VALUES (1,'synthetic-bm4-ip-key',1,1,'sender@example.invalid',1)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT)`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT,description TEXT,create_time INT,update_time INT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,recipient TEXT)`,
	} {
		execute(query)
	}
	public.SetCache("language", "en", 0)
	public.SetCache(public.ROOT_PATH+"/languages/en/server.json", map[string]string{}, 0)
	server := g.Server("bm4-ip-" + schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(batch_mail.NewV1(), okwhipcontroller.NewV1())
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	origin := fmt.Sprintf("http://127.0.0.1:%d/api", server.GetListenedPort())
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(path, key string, body interface{}) map[string]interface{} {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequest(http.MethodPost, origin+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("x-api-key", key)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode == http.StatusNotFound {
			return map[string]interface{}{"http_status": float64(http.StatusNotFound)}
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("unexpected HTTP %d: %s", response.StatusCode, raw)
		}
		var result map[string]interface{}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("invalid response %s: %v", raw, err)
		}
		return result
	}
	zeroWrites := func() {
		t.Helper()
		for _, table := range []string{"api_mail_logs", "bm_contacts", "bm_contact_groups"} {
			count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM "`+table+`"`)
			if err != nil || count != 0 {
				t.Fatalf("refusal changed %s: rows=%d err=%v", table, count, err)
			}
		}
	}
	for _, rbacFlag := range []string{"", "true"} {
		for _, bm1Flag := range []string{"", "true"} {
			t.Run(fmt.Sprintf("rbac=%q/bm1=%q", rbacFlag, bm1Flag), func(t *testing.T) {
				t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", rbacFlag)
				t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", bm1Flag)
				for _, scenario := range []string{"mismatch", "first-error", "second-error"} {
					t.Run(scenario, func(t *testing.T) {
						execute("DROP TABLE IF EXISTS api_ip_whitelist")
						switch scenario {
						case "mismatch":
							execute("CREATE TABLE api_ip_whitelist(api_id INT,ip TEXT)")
							execute("INSERT INTO api_ip_whitelist VALUES (1,'192.0.2.50')")
						case "second-error":
							// First COUNT succeeds; comparing a client-IP string to
							// this deliberately invalid column type fails in PostgreSQL.
							execute("CREATE TABLE api_ip_whitelist(api_id INT,ip INTEGER)")
							execute("INSERT INTO api_ip_whitelist VALUES (1,42)")
						}
						for _, path := range []string{"/batch_mail/api/send", "/batch_mail/api/batch_send", "/okwhip/v1/send_many"} {
							body := map[string]interface{}{"recipient": "new-ip-test@example.invalid", "recipients": []string{"new-ip-test@example.invalid"},
								"items": []map[string]string{{"recipient": "first@example.invalid", "external_id": "BM4-first"}, {"recipient": "second@example.invalid", "external_id": "BM4-second"}}}
							got := call(path, "synthetic-bm4-ip-key", body)
							if strings.HasSuffix(path, "send_many") {
								if bm1Flag == "" {
									if got["http_status"] != float64(http.StatusNotFound) {
										t.Fatalf("disabled send_many is not 404: %+v", got)
									}
								} else {
									items, ok := got["data"].([]interface{})
									if !ok || len(items) != 2 {
										t.Fatalf("unexpected send_many response: %+v", got)
									}
									for _, item := range items {
										result := item.(map[string]interface{})
										assertIPRefusal(t, result["code"], result["ok"], result["error"], scenario)
									}
								}
							} else {
								assertIPRefusal(t, got["code"], got["success"], got["msg"], scenario)
							}
							zeroWrites()
						}
					})
				}
			})
		}
	}
}

func assertIPRefusal(t *testing.T, code, success, message interface{}, scenario string) {
	t.Helper()
	if code != float64(1002) || success != false {
		t.Fatalf("IP refusal code/status changed: code=%v success=%v message=%v", code, success, message)
	}
	text, ok := message.(string)
	if !ok || (scenario == "mismatch" && !strings.Contains(text, "IP not allowed")) ||
		(scenario == "first-error" && !strings.Contains(text, "does not exist")) ||
		(scenario == "second-error" && !strings.Contains(text, "invalid input syntax for type integer")) {
		t.Fatalf("IP mismatch and database errors were not distinct: %s: %v", scenario, message)
	}
}
