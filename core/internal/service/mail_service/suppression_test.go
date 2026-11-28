package mail_service

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

type u1SMTP struct {
	listener   net.Listener
	envelopes  atomic.Int32
	deliveries atomic.Int32
	first      func()
}

func smtpFixture(t *testing.T) *u1SMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &u1SMTP{listener: listener}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn)
		}
	}()
	return server
}
func (s *u1SMTP) serve(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReader(conn)
	fmt.Fprint(conn, "220 synthetic SMTP\r\n")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "EHLO"):
			fmt.Fprint(conn, "250-localhost\r\n250 AUTH PLAIN\r\n")
		case strings.HasPrefix(line, "AUTH"):
			fmt.Fprint(conn, "235 authenticated\r\n")
		case strings.HasPrefix(line, "MAIL"):
			count := s.envelopes.Add(1)
			if count == 1 && s.first != nil {
				s.first()
				fmt.Fprint(conn, "451 synthetic stale connection\r\n")
			} else {
				fmt.Fprint(conn, "250 ok\r\n")
			}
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
			s.deliveries.Add(1)
			fmt.Fprint(conn, "250 accepted\r\n")
		case strings.HasPrefix(line, "QUIT"):
			fmt.Fprint(conn, "221 bye\r\n")
			return
		default:
			fmt.Fprint(conn, "250 ok\r\n")
		}
	}
}
func (s *u1SMTP) sender() *EmailSender {
	host, port, _ := net.SplitHostPort(s.listener.Addr().String())
	return &EmailSender{Email: "sender@example.invalid", UserName: "sender@example.invalid", Password: "synthetic", Host: host, Port: port}
}
func u1MailDB(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("requires isolated local PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_smtp_%d", time.Now().UnixNano())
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
	for _, statement := range suppression.SchemaStatements() {
		if _, err = db.Exec(context.Background(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func TestU1SMTPPolicyEachAttempt(t *testing.T) {
	db := u1MailDB(t)
	ctx := context.Background()
	message := NewMessage("synthetic", "<p>fixture</p>")
	add := func() {
		_, err := db.Exec(ctx, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','example.invalid','synthetic','fixture',0,0,'fixture') ON CONFLICT DO NOTHING`)
		if err != nil {
			t.Error(err)
		}
	}
	clear := func() {
		if _, err := db.Exec(ctx, `DELETE FROM okwhip_suppressions`); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("blocked_has_zero_SMTP_envelopes", func(t *testing.T) {
		add()
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		err := sender.SendWithContext(ctx, message, []string{"person@example.invalid"})
		if !suppression.IsSuppressed(err) || server.envelopes.Load() != 0 {
			t.Fatalf("err=%v envelopes=%d", err, server.envelopes.Load())
		}
	})
	t.Run("invalid_recipients_are_permanent_with_zero_SMTP", func(t *testing.T) {
		clear()
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		for _, invalid := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
			err := sender.SendWithContext(ctx, message, []string{invalid})
			if !suppression.IsRecipientError(err) || server.envelopes.Load() != 0 || server.deliveries.Load() != 0 {
				t.Fatalf("invalid recipient reached SMTP: %v", err)
			}
		}
	})
	t.Run("lookup_failure_has_zero_SMTP", func(t *testing.T) {
		clear()
		db.Exec(ctx, `ALTER TABLE okwhip_suppressions RENAME TO temporarily_unavailable`)
		defer db.Exec(ctx, `ALTER TABLE temporarily_unavailable RENAME TO okwhip_suppressions`)
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		err := sender.SendWithContext(ctx, message, []string{"person@example.invalid"})
		if err == nil || suppression.IsSuppressed(err) || server.envelopes.Load() != 0 {
			t.Fatalf("err=%v envelopes=%d", err, server.envelopes.Load())
		}
	})
	t.Run("allowed_delivers_once", func(t *testing.T) {
		clear()
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		if err := sender.SendWithContext(ctx, message, []string{"person@example.invalid"}); err != nil {
			t.Fatal(err)
		}
		if server.deliveries.Load() != 1 {
			t.Fatal("missing SMTP delivery")
		}
	})
	t.Run("reconnect_retry_rechecks_policy", func(t *testing.T) {
		clear()
		server := smtpFixture(t)
		server.first = add
		sender := server.sender()
		defer sender.Close()
		err := sender.SendWithContext(ctx, message, []string{"person@example.invalid"})
		if !suppression.IsSuppressed(err) || server.envelopes.Load() != 1 || server.deliveries.Load() != 0 {
			t.Fatalf("err=%v envelopes=%d deliveries=%d", err, server.envelopes.Load(), server.deliveries.Load())
		}
	})
	t.Run("unsubscribe_and_operator_exemption", func(t *testing.T) {
		add()
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		if err := sender.Send(message, []string{"person@example.invalid"}); err != nil {
			t.Fatal(err)
		}
		if server.deliveries.Load() != 1 {
			t.Fatal("exempt mail blocked")
		}
	})
	t.Run("off_never_looks_up_missing_table", func(t *testing.T) {
		t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
		db.Exec(ctx, `ALTER TABLE okwhip_suppressions RENAME TO disabled_table`)
		defer db.Exec(ctx, `ALTER TABLE disabled_table RENAME TO okwhip_suppressions`)
		server := smtpFixture(t)
		sender := server.sender()
		defer sender.Close()
		if err := sender.SendWithContext(ctx, message, []string{"person@example.invalid"}); err != nil {
			t.Fatal(err)
		}
		if server.deliveries.Load() != 1 {
			t.Fatal("off path changed")
		}
	})
}
