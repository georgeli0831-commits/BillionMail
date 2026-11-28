package batch_mail

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/webhook"
	"billionmail-core/internal/service/public"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func TestBM2ApplicationCapturePostgres(t *testing.T) {
	if os.Getenv("BM2_TEST_POSTGRES") != "true" {
		t.Skip("set BM2_TEST_POSTGRES=true for isolated local fixture")
	}
	t.Setenv("BM2_APP_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBM2ApplicationCaptureFixture$", "-test.v", "-test.timeout=45s")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

func bm2ApplicationFixture(t *testing.T) gdb.DB {
	t.Helper()
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm2_app_capture_%d", time.Now().UnixNano())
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
	for _, query := range []string{
		`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`,
		`INSERT INTO bm_options VALUES ('unsubscribe_jwt_secret','synthetic-bm2-unsubscribe-only'),('reverse_proxy_domain','https://example.invalid')`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT UNIQUE,description TEXT,create_time INT,update_time INT,send_unsubscribe_email INT DEFAULT 0)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,attribs JSONB DEFAULT '{}',last_active_at INT,UNIQUE(email,group_id))`,
		`CREATE TABLE api_templates(id INT PRIMARY KEY,group_id INT,api_name TEXT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,recipient TEXT,message_id TEXT,addresser TEXT,status SMALLINT,error_message TEXT,send_time INT,create_time INT,attribs JSONB)`,
		`CREATE TABLE unsubscribe_records(id SERIAL PRIMARY KEY,email TEXT,group_id INT,template_id INT,task_id INT,unsubscribe_time BIGINT)`,
		`CREATE TABLE bm_operation_logs(user_id INT,type TEXT,log TEXT,ip TEXT,info TEXT,addtime INT)`,
		`INSERT INTO bm_contact_groups(id,name) VALUES (1,'linked'),(2,'no-api'),(3,'api_group_30')`,
		`INSERT INTO api_templates VALUES (10,1,'first'),(20,1,'second'),(30,0,'automatic')`,
	} {
		if _, err = db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range webhook.SchemaStatements() {
		if _, err = db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	public.SetCache("language", "en", 0)
	public.SetCache(public.ROOT_PATH+"/languages/en/server.json", map[string]string{}, 0)
	return db
}
