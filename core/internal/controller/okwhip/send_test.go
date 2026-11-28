package okwhip

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"billionmail-core/internal/controller/batch_mail"
	"billionmail-core/internal/service/middlewares"
	service "billionmail-core/internal/service/okwhip"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestLivePostgresSendContractAndLegacyRegression(t *testing.T) {
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm1_api_%d", time.Now().UnixNano())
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
	// api_name exists in production. Keep it in this sparse fixture too: the
	// pinned pgsql driver's field introspection spans same-name tables in sibling
	// schemas, including the BM2 API-template fixture during parallel package runs.
	for _, statement := range []string{
		`CREATE TABLE api_templates(id SERIAL PRIMARY KEY,api_key VARCHAR(64),api_name TEXT,active INT,template_id INT,addresser TEXT,group_id INT)`,
		`CREATE TABLE email_templates(id SERIAL PRIMARY KEY)`,
		`CREATE TABLE api_ip_whitelist(id SERIAL PRIMARY KEY,api_id INT,ip TEXT)`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT UNIQUE,description TEXT,create_time INT,update_time INT)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,UNIQUE(email,group_id))`,
		`CREATE TABLE mailbox(username TEXT,password_encode TEXT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INTEGER NOT NULL,recipient TEXT NOT NULL,message_id TEXT NOT NULL,
 addresser TEXT NOT NULL,status SMALLINT NOT NULL,error_message TEXT,send_time INTEGER NOT NULL,create_time INTEGER NOT NULL,attribs JSONB)`,
		`INSERT INTO email_templates(id) VALUES (1)`,
		`INSERT INTO bm_contact_groups(name) VALUES ('fixture')`,
		`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES ('blocked@example.invalid',1,0,1,0)`,
		`INSERT INTO api_templates(id,api_key,active,template_id,addresser,group_id) VALUES (1,'synthetic-http-key',1,1,'sender@example.invalid',1)`,
	} {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	password := hex.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte("synthetic-never-used-for-smtp"))))
	if _, err = db.Exec(ctx, "INSERT INTO mailbox(username,password_encode) VALUES (?,?)", "sender@example.invalid", password); err != nil {
		t.Fatal(err)
	}
	s := g.Server("bm1-fixture-" + schema)
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(batch_mail.NewV1(), NewV1())
	})
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	origin := fmt.Sprintf("http://127.0.0.1:%d/api", s.GetListenedPort())
	client := &http.Client{Timeout: 10 * time.Second}
	var lastBody []byte
	call := func(path string, body interface{}, key string) map[string]interface{} {
		t.Helper()
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", origin+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", key)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		lastBody, err = io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusNotFound {
			return map[string]interface{}{"http_status": float64(http.StatusNotFound)}
		}
		var result map[string]interface{}
		if err = json.Unmarshal(lastBody, &result); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return result
	}
	count := func() int {
		value, err := db.GetCount(ctx, "SELECT COUNT(*) FROM api_mail_logs")
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	t.Setenv(service.FeatureFlag, "")
	legacy := call("/batch_mail/api/send", map[string]interface{}{"recipient": "legacy@example.invalid", "external_id": "ignored invalid id"}, "synthetic-http-key")
	if legacy["success"] != true || legacy["data"] != nil || legacy["code"] != float64(0) {
		t.Fatalf("legacy changed: %+v", legacy)
	}
	if string(bytes.TrimSpace(lastBody)) != `{"success":true,"code":0,"msg":"Email sent successfully","data":null}` {
		t.Fatalf("legacy single response bytes changed: %s", lastBody)
	}
	for index, value := range []interface{}{map[string]interface{}{"id": "ignored"}, []string{"ignored"}, 123, nil} {
		result := call("/batch_mail/api/send", map[string]interface{}{"recipient": fmt.Sprintf("ignored%d@example.invalid", index), "external_id": value}, "synthetic-http-key")
		if result["success"] != true || result["data"] != nil {
			t.Fatalf("off mode must ignore type %T: %+v", value, result)
		}
	}
	legacyBatch := call("/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{"batch-legacy@example.invalid"}}, "synthetic-http-key")
	if legacyBatch["success"] != true || string(bytes.TrimSpace(lastBody)) != `{"success":true,"code":0,"msg":"Batch email send request accepted, 1 emails queued","data":null}` {
		t.Fatalf("legacy batch response bytes changed: %s", lastBody)
	}
	// Off mode above runs against the original schema with no BM1 columns/tables.
	for _, statement := range service.SchemaStatements() {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(service.FeatureFlag, "true")
	for _, value := range []interface{}{map[string]interface{}{"id": "invalid"}, []string{"invalid"}, 123, ""} {
		result := call("/batch_mail/api/send", map[string]interface{}{"recipient": "invalidtype@example.invalid", "external_id": value}, "synthetic-http-key")
		if result["code"] != float64(1003) {
			t.Fatalf("on mode accepted type %T: %+v", value, result)
		}
	}
	one := map[string]interface{}{"recipient": "one@example.invalid", "external_id": "OMS-http-one", "attribs": map[string]string{"opening": "First"}}
	first := call("/batch_mail/api/send", one, "synthetic-http-key")
	ids, ok := first["data"].(map[string]interface{})
	if !ok || first["success"] != true || ids["log_id"] == nil || ids["message_id"] == "" || ids["external_id"] != "OMS-http-one" {
		t.Fatalf("ids: %+v", first)
	}
	before := count()
	duplicate := call("/batch_mail/api/send", one, "synthetic-http-key")
	if duplicate["code"] != float64(1006) || duplicate["data"].(map[string]interface{})["log_id"] != ids["log_id"] || count() != before {
		t.Fatalf("duplicate: %+v", duplicate)
	}
	// Exercise the full shared path with a contact that did not exist before these
	// requests, not just the final Enqueue transaction.
	for _, statement := range []string{
		`CREATE FUNCTION delay_fixture_contact() RETURNS TRIGGER AS $$ BEGIN
 IF NEW.email LIKE 'concurrent-%' THEN PERFORM pg_sleep(0.05); END IF; RETURN NEW; END $$ LANGUAGE plpgsql`,
		`CREATE TRIGGER bm1_fixture_contact_race BEFORE INSERT ON bm_contacts FOR EACH ROW EXECUTE FUNCTION delay_fixture_contact()`,
		`CREATE FUNCTION delay_fixture_group() RETURNS TRIGGER AS $$ BEGIN
 IF NEW.name='api_group_1' THEN PERFORM pg_sleep(0.05); END IF; RETURN NEW; END $$ LANGUAGE plpgsql`,
		`CREATE TRIGGER bm1_fixture_group_race BEFORE INSERT ON bm_contact_groups FOR EACH ROW EXECUTE FUNCTION delay_fixture_group()`,
	} {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	runConcurrent := func(recipient, externalID string) {
		start := count()
		var concurrent sync.WaitGroup
		var accepted atomic.Int32
		for index := 0; index < 40; index++ {
			concurrent.Add(1)
			go func() {
				defer concurrent.Done()
				data, _ := json.Marshal(map[string]string{"recipient": recipient, "external_id": externalID})
				request, _ := http.NewRequest("POST", origin+"/batch_mail/api/send", bytes.NewReader(data))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("x-api-key", "synthetic-http-key")
				response, err := client.Do(request)
				if err != nil {
					t.Error(err)
					return
				}
				defer response.Body.Close()
				var result map[string]interface{}
				if err = json.NewDecoder(response.Body).Decode(&result); err != nil {
					t.Error(err)
					return
				}
				if result["success"] == true {
					accepted.Add(1)
				} else if result["code"] != float64(1006) {
					t.Errorf("concurrent full path returned %+v", result)
				}
			}()
		}
		concurrent.Wait()
		if accepted.Load() != 1 || count() != start+1 {
			t.Fatalf("full-path %s accepted=%d queued_delta=%d", externalID, accepted.Load(), count()-start)
		}
	}
	runConcurrent("concurrent-new@example.invalid", "OMS-concurrent-new")
	if _, err = db.Exec(ctx, "UPDATE api_templates SET group_id=0 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	runConcurrent("concurrent-auto@example.invalid", "OMS-concurrent-auto")
	if _, err = db.Exec(ctx, `INSERT INTO bm_contacts(email,group_id,active,status,create_time)
 SELECT 'auto-blocked@example.invalid',id,0,1,0 FROM bm_contact_groups WHERE name='api_group_1'`); err != nil {
		t.Fatal(err)
	}
	autoBlocked := call("/batch_mail/api/send", map[string]string{"recipient": "auto-blocked@example.invalid", "external_id": "auto-blocked"}, "synthetic-http-key")
	if autoBlocked["code"] != float64(1003) {
		t.Fatalf("auto group opt-out ignored: %+v", autoBlocked)
	}
	if _, err = db.Exec(ctx, "UPDATE api_templates SET group_id=1 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	none := call("/batch_mail/api/send", map[string]string{"recipient": "noid@example.invalid"}, "synthetic-http-key")
	if none["success"] != true || none["data"].(map[string]interface{})["external_id"] != nil {
		t.Fatalf("noid: %+v", none)
	}
	items := []service.Item{{Recipient: "alpha@example.invalid", ExternalID: "alpha", Attribs: map[string]string{"opening": "Alpha"}},
		{Recipient: "blocked@example.invalid", ExternalID: "blocked"}, {Recipient: "omega@example.invalid", ExternalID: "omega", Attribs: map[string]string{"opening": "Omega"}}}
	many := call("/okwhip/v1/send_many", map[string]interface{}{"items": items}, "synthetic-http-key")
	rows := many["data"].([]interface{})
	if many["success"] != true || len(rows) != 3 || rows[0].(map[string]interface{})["ok"] != true || rows[1].(map[string]interface{})["code"] != float64(1003) || rows[2].(map[string]interface{})["ok"] != true {
		t.Fatalf("many: %+v", many)
	}
	for _, id := range []string{"alpha", "omega"} {
		row, err := db.GetOne(ctx, "SELECT attribs->>'opening' AS opening FROM api_mail_logs WHERE external_id=?", id)
		if err != nil || row["opening"].String() == "" {
			t.Fatal("per-recipient variables missing")
		}
	}
	before = count()
	invalid := call("/okwhip/v1/send_many", map[string]interface{}{"items": []service.Item{items[0], {Recipient: "invalid", ExternalID: "invalid"}}}, "synthetic-http-key")
	if invalid["success"] != false || count() != before {
		t.Fatal("invalid batch queued a valid prefix")
	}
	oversize := call("/okwhip/v1/send_many", map[string]interface{}{"items": make([]service.Item, 101)}, "synthetic-http-key")
	if oversize["success"] != false || count() != before {
		t.Fatal("101 items accepted")
	}
	invalidKey := call("/batch_mail/api/send", one, "wrong-synthetic-key")
	if invalidKey["code"] != float64(1001) {
		t.Fatalf("auth: %+v", invalidKey)
	}
	if _, err = db.Exec(ctx, "INSERT INTO api_ip_whitelist(api_id,ip) VALUES (1,'203.0.113.10')"); err != nil {
		t.Fatal(err)
	}
	ipDenied := call("/okwhip/v1/send_many", map[string]interface{}{"items": items[:1]}, "synthetic-http-key")
	if ipDenied["data"].([]interface{})[0].(map[string]interface{})["code"] != float64(1002) || count() != before {
		t.Fatalf("IP check: %+v", ipDenied)
	}
	t.Setenv(service.FeatureFlag, "")
	off := call("/okwhip/v1/send_many", map[string]interface{}{"items": items[:1]}, "synthetic-http-key")
	if off["http_status"] != float64(http.StatusNotFound) || count() != before {
		t.Fatal("disabled BM1 queued an item")
	}
}
