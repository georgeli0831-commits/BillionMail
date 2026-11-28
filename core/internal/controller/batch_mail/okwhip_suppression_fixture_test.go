package batch_mail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	batchcontroller "billionmail-core/internal/controller/batch_mail"
	okwhipcontroller "billionmail-core/internal/controller/okwhip"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/webhook"
	"billionmail-core/internal/service/public"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestU1SubmissionPostgres(t *testing.T) {
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL fixture")
	}
	t.Setenv("U1_SUBMISSION_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestU1SubmissionFixture$", "-test.v", "-test.timeout=45s")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}

type u1SubmissionFixture struct {
	db   gdb.DB
	call func(string, interface{}) map[string]interface{}
}

func newU1SubmissionFixture(t *testing.T) u1SubmissionFixture {
	t.Helper()
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_submit_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	queries := []string{
		`CREATE TABLE api_templates(id INT PRIMARY KEY,api_key TEXT,active INT,template_id INT,addresser TEXT,group_id INT)`,
		`INSERT INTO api_templates VALUES (1,'synthetic-u1-key',1,1,'sender@example.invalid',1),(2,'synthetic-u1-auto-key',1,1,'sender@example.invalid',0)`,
		`CREATE TABLE api_ip_whitelist(api_id INT,ip TEXT)`,
		`CREATE TABLE email_templates(id INT PRIMARY KEY,content TEXT)`, `INSERT INTO email_templates VALUES (1,'synthetic')`,
		`CREATE TABLE mailbox(username TEXT PRIMARY KEY,password_encode TEXT)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,attribs JSONB DEFAULT '{}',UNIQUE(email,group_id))`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT UNIQUE,description TEXT,create_time INT,update_time INT)`,
		`INSERT INTO bm_contact_groups(id,name) VALUES (1,'synthetic'),(2,'campaign-blocked'),(3,'campaign-mixed')`,
		`SELECT setval('bm_contact_groups_id_seq',3)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,recipient TEXT,message_id TEXT,addresser TEXT,status SMALLINT,error_message TEXT,send_time INT,create_time INT,attribs JSONB)`,
		`CREATE TABLE abnormal_recipient(recipient TEXT,count INT)`,
		`CREATE TABLE recipient_info(id SERIAL PRIMARY KEY,task_id INT,recipient TEXT,is_sent INT,sent_time BIGINT,message_id TEXT,create_time BIGINT,UNIQUE(task_id,recipient))`,
		`CREATE TABLE email_tasks(id SERIAL PRIMARY KEY,task_name TEXT,addresser TEXT,subject TEXT,full_name TEXT,recipient_count INT,task_process INT,pause INT,template_id INT,is_record INT,unsubscribe INT,threads INT,track_open INT,track_click INT,start_time INT,create_time INT,update_time INT,active INT,remark TEXT,add_type INT,group_id INT,tag_ids TEXT,tag_logic TEXT)`,
	}
	queries = append(queries, okwhip.SchemaStatements()...)
	queries = append(queries, suppression.SchemaStatements()...)
	queries = append(queries, webhook.SchemaStatements()...)
	for _, q := range queries {
		if _, err = db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	password := hex.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte("synthetic-u1-password"))))
	if _, err = db.Exec(ctx, `INSERT INTO mailbox VALUES ('sender@example.invalid',?)`, password); err != nil {
		t.Fatal(err)
	}
	public.SetCache("language", "en", 0)
	public.SetCache(public.ROOT_PATH+"/languages/en/server.json", map[string]string{}, 0)
	server := g.Server("u1-submission-" + schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(batchcontroller.NewV1(), okwhipcontroller.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := http.Client{Timeout: 10 * time.Second}
	call := func(path string, body interface{}) map[string]interface{} {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api%s", server.GetListenedPort(), path), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", "synthetic-u1-key")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var result map[string]interface{}
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatalf("HTTP %d %+v", res.StatusCode, result)
		}
		return result
	}
	return u1SubmissionFixture{db: db, call: call}
}
