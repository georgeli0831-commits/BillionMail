package public_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"testing"
	"time"

	"billionmail-core/internal/service/public"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestU0LanguageDefaultsAndExplicitPreferences(t *testing.T) {
	if os.Getenv("U0_TEST_POSTGRES") != "true" {
		t.Skip("set U0_TEST_POSTGRES=true for disposable local language fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("ui_lang_%d", time.Now().UnixNano())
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
		public.RemoveCache("language")
	})
	exec := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`)
	public.RemoveCache("language")
	server := g.Server("ui-language-" + schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.BindHandler("/language", func(r *ghttp.Request) {
		r.Response.WriteJson(map[string]string{"language": public.GetLanguageFromCtx(r.Context())})
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	origin := fmt.Sprintf("http://127.0.0.1:%d/language", server.GetListenedPort())
	client := &http.Client{Timeout: 5 * time.Second}
	read := func(client *http.Client, suffix, want string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, origin+suffix, nil)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body map[string]string
		if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["language"] != want {
			t.Fatalf("got %q want %q", body["language"], want)
		}
	}
	read(client, "", "zh")
	count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM bm_options`)
	if err != nil || count != 0 {
		t.Fatal("browser header persisted a preference", count, err)
	}
	exec(`INSERT INTO bm_options VALUES ('CurrentLanguage','')`)
	read(client, "", "zh")
	for _, language := range []string{"en", "ja"} {
		exec(`UPDATE bm_options SET value=? WHERE name='CurrentLanguage'`, language)
		public.RemoveCache("language")
		read(client, "", language)
		value, err := db.GetValue(ctx, `SELECT value FROM bm_options WHERE name='CurrentLanguage'`)
		if err != nil || value.String() != language {
			t.Fatal("saved choice changed", err)
		}
	}
	public.SetCache("language", "en", 60)
	read(client, "", "en")
	jar, _ := cookiejar.New(nil)
	sessionClient := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	read(sessionClient, "?lang=zh", "zh")
	read(sessionClient, "", "zh")
	public.RemoveCache("language")
	exec(`ALTER TABLE bm_options RENAME TO unavailable_options`)
	read(client, "", "zh")
}
