package abtracking_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/mailhealth"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Only the local disposable outreach fixture. Requests are simulated in
// memory, without SMTP or following redirects.
func TestAmandaSignalsPostgres(t *testing.T) {
	if os.Getenv("OKWHIP_OUTREACH_TEST_POSTGRES") != "true" {
		t.Skip("isolated PostgreSQL fixture required")
	}
	ctx := context.Background()
	schema := "amanda_tracking_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	port := os.Getenv("OKWHIP_OUTREACH_TEST_PORT")
	if port == "" {
		port = "25637"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n < 1024 {
		t.Fatal("invalid fixture port")
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "outreach_fixture",
		Pass: "synthetic-outreach-fixture-only", Name: "outreach_fixture", Namespace: schema}
	previous := gdb.GetConfig(gdb.DefaultGroupName)
	if err := gdb.SetConfigGroup(gdb.DefaultGroupName, gdb.ConfigGroup{node}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gdb.SetConfigGroup(gdb.DefaultGroupName, previous) })
	db := g.DB()
	t.Cleanup(func() { _ = db.Close(ctx) })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	t.Cleanup(func() { exec("DROP SCHEMA " + schema + " CASCADE") })
	for _, sql := range mailhealth.SchemaStatements() {
		exec(sql)
	}
	exec(`INSERT INTO okwhip_outreach_mailboxes (email,name,credential,limits,active,activated,updated_by)
 VALUES ('amanda@example.invalid','Amanda','fake','{}',false,1,1)`)
	for _, ref := range []string{"alice", "bob", "unreviewed"} {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES (?,?,'example.invalid','amanda@example.invalid',1,1,'sending','{"amanda_review_id":1,"confirmed":true,"batch_reviewed":true}',1)`, ref, ref+"@example.invalid")
	}
	exec("UPDATE okwhip_outreach_deliveries SET evidence='{}' WHERE reference='unreviewed'")
	issue := func(ref string, slot int, target string, valid bool) string {
		t.Helper()
		var token string
		err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			var err error
			token, err = abtracking.IssueAmanda(ctx, tx, ref, slot, "fixture", target, time.Now())
			return err
		})
		if valid != (err == nil) || valid != (len(token) == 43) {
			t.Fatalf("unexpected issuance %s %d: %v", ref, slot, err)
		}
		return token
	}
	const product = "https://okwhipwholesale.com/products"
	const whatsapp = "https://wa.me/15555550123?text=Price%20list"
	issue("unreviewed", 0, product, false)
	issue("alice", 0, "https://example.invalid/", false)
	issue("alice", -1, product, false)
	issue("alice", 16, product, false)
	pixel := issue("alice", -1, "", true)
	link := issue("alice", 0, product, true)
	wa := issue("alice", 15, whatsapp, true)
	other := issue("bob", 0, product, true)
	issue("alice", 0, product, false)
	if link == other {
		t.Fatal("shared tokens across recipients")
	}
	check := func(token, ref string, slot, hits, auto int) {
		t.Helper()
		row, err := db.GetOne(ctx, "SELECT * FROM okwhip_amanda_tracking WHERE reference=? AND slot=?", ref, slot)
		if err != nil || row.IsEmpty() {
			t.Fatalf("missing %s %d: %v", ref, slot, err)
		}
		if row["token_hash"].String() != fmt.Sprintf("%x", sha256.Sum256([]byte(token))) ||
			row["hits"].Int() != hits || row["automated"].Int() != auto ||
			(row["first_seen_at"].Int64() > 0) != (hits > 0) || row["last_seen_at"].Int64() < row["first_seen_at"].Int64() {
			t.Fatalf("bad attribution for %s %d, got %d hits and %d automated", ref, slot, row["hits"].Int(), row["automated"].Int())
		}
	}
	handler := g.Server(schema)
	handler.SetAddr("127.0.0.1:0")
	handler.SetDumpRouterMap(false)
	abtracking.Register(handler)
	if err := handler.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = handler.Shutdown() })
	visit := func(method, token, agent, purpose string, status int, dest string) {
		t.Helper()
		req := httptest.NewRequest(method, abtracking.PublicPath+"?m="+token, nil)
		req.Header.Set("User-Agent", agent)
		req.Header.Set("Sec-Purpose", purpose)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Location") != dest || rec.Header().Get("Cache-Control") != "no-store" ||
			rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("unexpected tracking response %s %d", method, rec.Code)
		}
		if method == "GET" && status == http.StatusOK {
			cfg, err := png.DecodeConfig(rec.Body)
			if err != nil || cfg.Width != 1 || cfg.Height != 1 || rec.Header().Get("Content-Type") != "image/png" {
				t.Error("bad pixel")
			}
		} else if rec.Body.Len() != 0 && rec.Body.String() != http.StatusText(status) {
			t.Error("response included more than a generic HTTP status")
		}
	}
	const browser = "Mozilla/5.0 (iPad) AppleWebKit/605.1.15"
	visit("GET", strings.Repeat("A", 43), browser, "", 404, "")
	visit("GET", link, browser, "", 302, product)
	check(link, "alice", 0, 0, 0)
	exec("UPDATE okwhip_outreach_deliveries SET state='accepted',sent_at=?", time.Now().Unix())
	visit("GET", pixel, "Proofpoint", "", 200, "")
	visit("HEAD", pixel, browser, "", 200, "")
	visit("GET", link, browser, "prefetch", 302, product)
	check(pixel, "alice", -1, 0, 2)
	check(link, "alice", 0, 0, 1)
	visit("GET", pixel, browser, "", 200, "")
	visit("GET", wa, browser, "", 302, whatsapp)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); visit("GET", link, browser, "", 302, product) }()
	}
	wg.Wait()
	check(pixel, "alice", -1, 1, 2)
	check(link, "alice", 0, 1, 1)
	check(wa, "alice", 15, 1, 0)
	check(other, "bob", 0, 0, 0)
	exec("UPDATE okwhip_amanda_tracking SET first_seen_at=1,last_seen_at=1 WHERE reference='alice' AND slot=0")
	visit("GET", link, browser, "", 302, product)
	check(link, "alice", 0, 2, 1)
	exec("UPDATE okwhip_amanda_tracking SET issued_at=? WHERE reference='bob'", time.Now().Add(-31*24*time.Hour).Unix())
	visit("GET", other, browser, "", 302, product)
	visit("HEAD", other, browser, "", 302, product)
	check(other, "bob", 0, 0, 0)
	exec("UPDATE okwhip_amanda_tracking SET target='https://example.invalid/' WHERE reference='bob'")
	visit("GET", other, browser, "", 404, "")
}
