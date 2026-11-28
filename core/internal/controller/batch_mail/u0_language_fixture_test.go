package batch_mail_test

import (
	"billionmail-core/internal/controller/batch_mail"
	okwhipcontroller "billionmail-core/internal/controller/okwhip"
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/public"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type u0LanguageFixture struct {
	db     gdb.DB
	origin string
	client *http.Client
}

func u0RealLanguageFixture(t *testing.T) *u0LanguageFixture {
	t.Helper()
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u0_send_language_%d", time.Now().UnixNano())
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
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	for _, statement := range []string{
		`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`,
		`CREATE TABLE api_templates(id SERIAL PRIMARY KEY,api_key TEXT,active INT,template_id INT,addresser TEXT,group_id INT)`,
		`CREATE TABLE email_templates(id SERIAL PRIMARY KEY)`,
		`CREATE TABLE api_ip_whitelist(id SERIAL PRIMARY KEY,api_id INT,ip TEXT)`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT UNIQUE,description TEXT,create_time INT,update_time INT)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,UNIQUE(email,group_id))`,
		`CREATE TABLE mailbox(username TEXT,password_encode TEXT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,recipient TEXT,message_id TEXT,addresser TEXT,status SMALLINT,error_message TEXT,send_time INT,create_time INT,attribs JSONB)`,
		`INSERT INTO email_templates VALUES (1)`,
		`INSERT INTO bm_contact_groups(name) VALUES ('synthetic language fixture')`,
		`INSERT INTO api_templates VALUES (1,'synthetic-u0-language-key',1,1,'sender@example.invalid',1)`,
	} {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	password := hex.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte("synthetic-never-used-for-smtp"))))
	if _, err = db.Exec(ctx, `INSERT INTO mailbox VALUES (?,?)`, "sender@example.invalid", password); err != nil {
		t.Fatal(err)
	}
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH, err = filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { public.ROOT_PATH = previousRoot })
	public.RemoveCache("language")
	for _, language := range []string{"en", "zh"} {
		public.RemoveCache(filepath.Join(public.ROOT_PATH, "languages", language, "server.json"))
	}
	// Exercise real repository packs, never the empty-map fixtures used elsewhere.
	if public.LangVar("en", "API key is invalid", nil) != "API key is invalid" || public.LangVar("zh", "API key is invalid", nil) != "API密钥无效" || public.LangVar("zh", "Success", nil) != "成功" {
		t.Fatal("real en/zh language packs were not loaded")
	}
	server := g.Server("u0-send-language-" + schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(batch_mail.NewV1(), okwhipcontroller.NewV1(), settings.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	return &u0LanguageFixture{db: db, origin: fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort()), client: &http.Client{Timeout: 10 * time.Second}}
}

func (f *u0LanguageFixture) request(t *testing.T, method, path, key, accept string, body interface{}) []byte {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(method, f.origin+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-api-key", key)
	request.Header.Set("Accept-Language", accept)
	response, err := f.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 {
		t.Fatalf("HTTP %s %s status=%d body=%s error=%v", method, path, response.StatusCode, raw, err)
	}
	return bytes.TrimSpace(raw)
}
