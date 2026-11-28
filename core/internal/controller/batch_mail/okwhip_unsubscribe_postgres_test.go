package batch_mail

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
	"testing"
	"time"

	"billionmail-core/internal/service/middlewares"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// This fixture starts only the API on loopback. No sender worker or SMTP stack
// is started; queued rows and contacts exist solely in a disposable schema.
func TestUnsubscribeHTTPPostgres(t *testing.T) {
	if os.Getenv("BM01_TEST_POSTGRES") != "true" {
		t.Skip("set BM01_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm01_unsubscribe_%d", time.Now().UnixNano())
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
		if err := admin.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	exec := func(statement string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`CREATE TABLE api_templates(id SERIAL PRIMARY KEY,api_key VARCHAR(64),active INT,template_id INT,addresser TEXT,group_id INT)`,
		`CREATE TABLE email_templates(id SERIAL PRIMARY KEY)`,
		`CREATE TABLE api_ip_whitelist(id SERIAL PRIMARY KEY,api_id INT,ip TEXT)`,
		`CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT UNIQUE,description TEXT,create_time INT,update_time INT)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,UNIQUE(email,group_id))`,
		`CREATE TABLE mailbox(username TEXT,password_encode TEXT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,recipient TEXT,message_id TEXT,addresser TEXT,status SMALLINT,error_message TEXT,send_time INT,create_time INT,attribs JSONB)`,
		`INSERT INTO email_templates(id) VALUES (1)`,
		`INSERT INTO bm_contact_groups(name) VALUES ('specified'),('api_group_1'),('other')`,
		`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES ('blocked@example.invalid',1,0,1,0),('blocked@example.invalid',2,0,1,0),('active@example.invalid',1,1,1,0),('active@example.invalid',2,1,1,0),('other-only@example.invalid',3,0,1,0)`,
		`INSERT INTO api_templates(id,api_key,active,template_id,addresser,group_id) VALUES (1,'synthetic-unsubscribe-key',1,1,'sender@example.invalid',1)`,
	} {
		exec(statement)
	}
	password := hex.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte("synthetic-never-used-for-smtp"))))
	exec("INSERT INTO mailbox(username,password_encode) VALUES (?,?)", "sender@example.invalid", password)
	s := g.Server("bm01-" + schema)
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(NewV1())
	})
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	origin := fmt.Sprintf("http://127.0.0.1:%d/api/batch_mail/api", s.GetListenedPort())
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(path string, data interface{}) (map[string]interface{}, string) {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, origin+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", "synthetic-unsubscribe-key")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTP %d: %s", resp.StatusCode, raw)
		}
		var result map[string]interface{}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result, string(bytes.TrimSpace(raw))
	}
	count := func(query string, args ...interface{}) int {
		t.Helper()
		n, err := db.GetCount(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, flag := range []string{"", "true"} {
		for _, groupID := range []int{1, 0} {
			t.Run(fmt.Sprintf("flag=%q/group=%d", flag, groupID), func(t *testing.T) {
				t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", flag)
				exec("UPDATE api_templates SET group_id=? WHERE id=1", groupID)
				exec("TRUNCATE api_mail_logs")
				contactGroup := groupID
				if groupID == 0 {
					contactGroup = 2
				}
				blocked, _ := call("/send", map[string]string{"recipient": "blocked@example.invalid"})
				if blocked["code"] != float64(1003) || blocked["success"] != false || count("SELECT COUNT(*) FROM api_mail_logs") != 0 {
					t.Fatalf("unsubscribed single queued or wrong code: %+v", blocked)
				}
				if count("SELECT COUNT(*) FROM bm_contacts WHERE email=? AND group_id=? AND active=0", "blocked@example.invalid", contactGroup) != 1 {
					t.Fatal("single request changed unsubscribe state")
				}
				// Only flag-off promises legacy success bytes. This fixture must
				// remain valid when BM1 later adds identifiers to flag-on sends.
				if flag == "" {
					active, raw := call("/send", map[string]string{"recipient": "active@example.invalid"})
					if active["success"] != true || raw != `{"success":true,"code":0,"msg":"Email sent successfully","data":null}` {
						t.Fatalf("active single response changed: %s", raw)
					}
					newEmail := fmt.Sprintf("new-%d-%t@example.invalid", groupID, flag == "true")
					for _, email := range []string{newEmail, "other-only@example.invalid"} {
						got, _ := call("/send", map[string]string{"recipient": email})
						if got["success"] != true || count("SELECT COUNT(*) FROM bm_contacts WHERE email=? AND group_id=? AND active=1", email, contactGroup) != 1 {
							t.Fatalf("valid/new group-scoped contact rejected: %+v", got)
						}
					}
					if count("SELECT COUNT(*) FROM api_mail_logs") != 3 {
						t.Fatal("valid single requests did not queue exactly once")
					}
				}
				exec("TRUNCATE api_mail_logs")
				allBlocked, _ := call("/batch_send", map[string]interface{}{"recipients": []string{"blocked@example.invalid"}})
				if allBlocked["code"] != float64(1003) || allBlocked["success"] != false || count("SELECT COUNT(*) FROM api_mail_logs") != 0 {
					t.Fatalf("unsubscribed batch queued or wrong code: %+v", allBlocked)
				}
				mixed, raw := call("/batch_send", map[string]interface{}{"recipients": []string{"blocked@example.invalid", "active@example.invalid"}})
				if mixed["success"] != true || raw != `{"success":true,"code":0,"msg":"Batch email send request accepted, 1 emails queued","data":null}` || count("SELECT COUNT(*) FROM api_mail_logs") != 1 || count("SELECT COUNT(*) FROM api_mail_logs WHERE recipient=?", "active@example.invalid") != 1 {
					t.Fatalf("mixed batch behavior changed: %s", raw)
				}
				if count("SELECT COUNT(*) FROM bm_contacts WHERE email=? AND group_id=? AND active=0", "blocked@example.invalid", contactGroup) != 1 {
					t.Fatal("batch request changed unsubscribe state")
				}
			})
		}
	}
}
