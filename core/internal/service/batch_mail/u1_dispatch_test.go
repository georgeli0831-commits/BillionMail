package batch_mail

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/suppression"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/panjf2000/ants/v2"
)

func dispatchDB(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("requires isolated local PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_dispatch_%d", time.Now().UnixNano())
	if _, err = admin.Exec(context.Background(), `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		db.Close(context.Background())
		admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close(context.Background())
	})
	ddl := []string{
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,recipient TEXT,addresser TEXT,message_id TEXT,status SMALLINT DEFAULT 0,error_message TEXT,send_time INT DEFAULT 0,create_time INT DEFAULT 0,attribs JSONB)`,
		`CREATE TABLE recipient_info(id SERIAL PRIMARY KEY,task_id INT,recipient TEXT,is_sent SMALLINT DEFAULT 0,sent_time INT DEFAULT 0,message_id TEXT DEFAULT '',create_time INT DEFAULT 0)`,
		`CREATE TABLE email_tasks(id INT PRIMARY KEY,subject TEXT,group_id INT,task_process SMALLINT DEFAULT 1)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active SMALLINT,status SMALLINT,attribs JSONB,create_time INT)`,
		`INSERT INTO email_tasks(id,subject) VALUES(1,'synthetic')`,
	}
	for _, statement := range append(ddl, suppression.SchemaStatements()...) {
		dispatchExec(t, db, statement)
	}
	return db
}
func dispatchExec(t *testing.T, db gdb.DB, sql string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
func dispatchState(t *testing.T, db gdb.DB, table, column string, id int) int {
	t.Helper()
	row, err := db.GetOne(context.Background(), "SELECT "+column+" FROM "+table+" WHERE id=?", id)
	if err != nil {
		t.Fatal(err)
	}
	return row[column].Int()
}
func dispatchServer(t *testing.T) (func(string) (*mail_service.EmailSender, error), *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				reader := bufio.NewReader(conn)
				fmt.Fprint(conn, "220 synthetic SMTP\r\n")
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						fmt.Fprint(conn, "250-localhost\r\n250 AUTH PLAIN\r\n")
					case strings.HasPrefix(line, "AUTH"):
						fmt.Fprint(conn, "235 auth\r\n")
					case strings.HasPrefix(line, "DATA"):
						fmt.Fprint(conn, "354 data\r\n")
						for {
							body, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							if body == ".\r\n" {
								break
							}
						}
						accepted.Add(1)
						fmt.Fprint(conn, "250 accepted\r\n")
					case strings.HasPrefix(line, "QUIT"):
						fmt.Fprint(conn, "221 bye\r\n")
						return
					default:
						fmt.Fprint(conn, "250 ok\r\n")
					}
				}
			}()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	return func(email string) (*mail_service.EmailSender, error) {
		return &mail_service.EmailSender{Email: email, UserName: email, Password: "synthetic", Host: host, Port: port}, nil
	}, &accepted
}
func TestU1DispatchPostgres(t *testing.T) {
	db := dispatchDB(t)
	ctx := context.Background()
	add := func() {
		dispatchExec(t, db, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','example.invalid','synthetic','fixture',0,0,'fixture') ON CONFLICT DO NOTHING`)
	}
	reset := func() {
		for _, table := range []string{"api_mail_logs", "recipient_info", "okwhip_suppressed_dispatch", "okwhip_suppressions"} {
			dispatchExec(t, db, "TRUNCATE "+table+" RESTART IDENTITY")
		}
	}
	task := &entity.EmailTask{Id: 1, Addresser: "sender@example.invalid", Subject: "synthetic"}
	t.Run("API_active_and_legacy_queued_before_ban", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO api_mail_logs(recipient) VALUES('person@example.invalid')`)
		add()
		log := ApiMailLog{Id: 1, Recipient: "person@example.invalid"}
		api := &entity.ApiTemplates{}
		if !suppression.IsSuppressed(sendApiMailWithSender(ctx, api, "synthetic", "fixture", log, nil)) {
			t.Fatal("active path did not refuse")
		}
		if !suppression.IsSuppressed(sendApiMail(ctx, api, "synthetic", "fixture", log)) {
			t.Fatal("legacy path did not refuse")
		}
		(&WorkerPool{}).processMail(ctx, log)
		ProcessApiMailQueue(ctx)
		if dispatchState(t, db, "api_mail_logs", "status", 1) != 4 {
			t.Fatal("suppressed API not terminal4")
		}
		dispatchExec(t, db, `DELETE FROM okwhip_suppressions`)
		if !suppression.IsSuppressed(apiDispatchGuard(ctx, log)) {
			t.Fatal("terminal suppression became replayable")
		}
	})
	t.Run("API_lookup_failure_remains_pending", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO api_mail_logs(recipient) VALUES('person@example.invalid')`)
		dispatchExec(t, db, `ALTER TABLE okwhip_suppressions RENAME TO unavailable`)
		defer dispatchExec(t, db, `ALTER TABLE unavailable RENAME TO okwhip_suppressions`)
		log := ApiMailLog{Id: 1, Recipient: "person@example.invalid"}
		err := sendApiMailWithSender(ctx, &entity.ApiTemplates{}, "synthetic", "fixture", log, nil)
		var lookup *suppression.LookupError
		if !errors.As(err, &lookup) {
			t.Fatalf("not retryable: %v", err)
		}
		(&WorkerPool{}).processMail(ctx, log)
		ProcessApiMailQueue(ctx)
		if dispatchState(t, db, "api_mail_logs", "status", 1) != 0 {
			t.Fatal("lookup failure became permanent")
		}
	})
	t.Run("API_allowed_reaches_synthetic_SMTP", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO api_mail_logs(recipient) VALUES('person@example.invalid')`)
		factory, count := dispatchServer(t)
		sender, _ := factory(task.Addresser)
		defer sender.Close()
		if err := sendApiMailWithSender(ctx, &entity.ApiTemplates{}, "synthetic", "fixture", ApiMailLog{Id: 1, Recipient: "person@example.invalid", MessageId: "synthetic@example.invalid"}, sender); err != nil {
			t.Fatal(err)
		}
		if count.Load() != 1 {
			t.Fatal("allowed API missing delivery")
		}
	})
	newExecutor := func(t *testing.T) (*TaskExecutor, *atomic.Int32) {
		factory, count := dispatchServer(t)
		pool, err := ants.NewPool(2)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Release)
		return &TaskExecutor{ctx: ctx, pool: pool, rateController: NewSimpleRateController(100000), senderFactory: factory}, count
	}
	t.Run("campaign_queued_before_ban_terminal_not_failed", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient,is_sent) VALUES(1,'person@example.invalid',2)`)
		add()
		executor, count := newExecutor(t)
		recipient := &entity.RecipientInfo{Id: 1, Recipient: "person@example.invalid"}
		if err := executor.processRecipientBatch(ctx, task, []*entity.RecipientInfo{recipient}, "fixture"); err != nil {
			t.Fatal(err)
		}
		if dispatchState(t, db, "recipient_info", "is_sent", 1) != 3 || count.Load() != 0 || executor.failedCount.Load() != 0 || executor.sentCount.Load() != 0 {
			t.Fatal("campaign policy counted as SMTP result")
		}
		complete, err := executor.isTaskComplete(ctx, 1)
		if err != nil || !complete {
			t.Fatalf("terminal completion=%v err=%v", complete, err)
		}
		dispatchExec(t, db, `DELETE FROM okwhip_suppressions`)
		if !suppression.IsSuppressed(executor.sendEmail(ctx, task, recipient, "fixture").Error) {
			t.Fatal("terminal campaign replayed")
		}
	})
	t.Run("same_running_campaign_recovers_reset_cursor", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient) VALUES(1,'person@example.invalid')`)
		dispatchExec(t, db, `ALTER TABLE okwhip_suppressions RENAME TO unavailable`)
		executor, count := newExecutor(t)
		runCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- executor.processTaskRecipients(runCtx, task, "fixture") }()
		time.Sleep(250 * time.Millisecond)
		if count.Load() != 0 || dispatchState(t, db, "recipient_info", "is_sent", 1) != 0 {
			t.Fatal("lookup failure sent or finalized")
		}
		complete, err := executor.isTaskComplete(ctx, 1)
		if err != nil || complete {
			t.Fatal("deferred task considered complete")
		}
		dispatchExec(t, db, `ALTER TABLE unavailable RENAME TO okwhip_suppressions`)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("same-running campaign did not recover")
		}
		if count.Load() != 1 || dispatchState(t, db, "recipient_info", "is_sent", 1) != 1 || executor.failedCount.Load() != 0 {
			t.Fatal("recovered recipient was skipped or falsely failed")
		}
	})
	t.Run("cancel_resets_fetched_but_unstarted", func(t *testing.T) {
		reset()
		dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient,is_sent) VALUES(1,'person@example.invalid',2)`)
		executor, count := newExecutor(t)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err := executor.processRecipientBatch(canceled, task, []*entity.RecipientInfo{{Id: 1, Recipient: "person@example.invalid"}}, "fixture")
		if err == nil || count.Load() != 0 || dispatchState(t, db, "recipient_info", "is_sent", 1) != 0 {
			t.Fatal("unstarted recipient stranded or sent")
		}
	})
	t.Run("invalid_normalization_is_permanent", func(t *testing.T) { reset(); testU1InvalidQueuedRecipients(t, db) })
	t.Run("disable_and_restart_retains_terminal_completion", func(t *testing.T) { reset(); testU1DisableRestart(t, db) })
}
