package campaign

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	v1 "billionmail-core/api/campaign/v1"
	"billionmail-core/internal/service/okwhip/suppression"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestU1PublicCampaignFormPostgres(t *testing.T) {
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_form_%d", time.Now().UnixNano())
	ctx := context.Background()
	if _, err = admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() { db.Close(ctx); admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`); admin.Close(ctx) })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range suppression.SchemaStatements() {
		exec(query)
	}
	exec(`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,attribs JSONB,create_time INT,UNIQUE(email,group_id))`)
	exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','blocked.invalid','synthetic','fixture',0,0,'fixture')`)
	server := g.Server(schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	// A synthetic session removes only the unrelated CSRF setup from this fixture;
	// the real Form controller and its contact transaction run over HTTP/Postgres.
	server.BindHandler("POST:/fixture/form", func(r *ghttp.Request) {
		if err := r.Session.Set("csrf_token", "synthetic"); err != nil {
			t.Error(err)
			return
		}
		_, err := (&ControllerV1{}).Form(r.Context(), &v1.FormReq{Email: r.Get("email").String(), GroupIds: []int{1}, Token: "synthetic"})
		if err != nil {
			t.Error(err)
		}
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Shutdown() })
	client := http.Client{Timeout: 5 * time.Second}
	post := func(email string) int {
		response, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/fixture/form", server.GetListenedPort()), "application/x-www-form-urlencoded", strings.NewReader(url.Values{"email": {email}}.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	if code := post("person@sub.blocked.invalid"); code != 503 {
		t.Fatalf("suppressed form status%d", code)
	}
	if err := sendConfirmationEmail(ctx, "person@sub.blocked.invalid", "synthetic"); !suppression.IsSuppressed(err) {
		t.Fatalf("confirmation bypassed: %v", err)
	}
	for _, invalid := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
		if code := post(invalid); code != 400 {
			t.Fatalf("invalid public form status %d", code)
		}
		if err := sendConfirmationEmail(ctx, invalid, "synthetic"); !suppression.IsRecipientError(err) {
			t.Fatalf("invalid public welcome error: %v", err)
		}
	}
	exec(`ALTER TABLE okwhip_suppressions RENAME TO unavailable`)
	if code := post("next@example.invalid"); code != 503 {
		t.Fatalf("lookup error form status%d", code)
	}
	if err := sendConfirmationEmail(ctx, "next@example.invalid", "synthetic"); err == nil || suppression.IsSuppressed(err) {
		t.Fatalf("lookup error confirmation bypassed: %v", err)
	}
	count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM bm_contacts`)
	if err != nil || count != 0 {
		t.Fatalf("blocked form contact rows%d %v", count, err)
	}
}
