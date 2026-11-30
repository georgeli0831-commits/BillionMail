package mail_service

import (
	"billionmail-core/internal/service/outboundpolicy"
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// A deterministic in-memory SMTP peer; no listening socket or external route.
type b2Pipe struct {
	sender   *EmailSender
	mu       sync.Mutex
	commands []string
	done     chan struct{}
}

func newB2Pipe(t *testing.T, reply func(string) string) *b2Pipe {
	t.Helper()
	local, peer := net.Pipe()
	_ = local.SetDeadline(time.Now().Add(5 * time.Second))
	_ = peer.SetDeadline(time.Now().Add(5 * time.Second))
	f := &b2Pipe{done: make(chan struct{})}
	go func() {
		defer close(f.done)
		defer peer.Close()
		_, _ = fmt.Fprint(peer, "220 synthetic.invalid\r\n")
		r := bufio.NewReader(peer)
		body := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			command := line
			if body {
				command = "BODY"
				if line == "." {
					command = "ENDDATA"
					body = false
				}
			}
			f.mu.Lock()
			f.commands = append(f.commands, command)
			f.mu.Unlock()
			if command == "BODY" {
				continue
			}
			response := ""
			if reply != nil {
				response = reply(command)
			}
			if command == "DATA" {
				body = true
			}
			if response == "" {
				switch {
				case strings.HasPrefix(command, "EHLO"):
					response = "250-localhost\r\n250 AUTH LOGIN PLAIN"
				case command == "AUTH LOGIN":
					response = "334 VXNlcm5hbWU6"
				case command == "DATA":
					response = "354 continue"
				case command == "QUIT":
					response = "221 bye"
				default:
					response = "250 ok"
				}
			}
			if _, err = fmt.Fprint(peer, response+"\r\n"); err != nil {
				return
			}
			if command == "QUIT" {
				return
			}
		}
	}()
	client, err := smtp.NewClient(local, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	f.sender = &EmailSender{Email: "sender@example.invalid", Host: "localhost", Port: "25", UserName: "fixture-user", Password: "fixture-password", client: client, connected: true}
	t.Cleanup(func() { _ = client.Close(); <-f.done })
	return f
}

func (f *b2Pipe) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, command := range f.commands {
		if strings.HasPrefix(command, prefix) {
			n++
		}
	}
	return n
}

func requireB2Closed(t *testing.T, f *b2Pipe) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(time.Second):
		t.Fatal("blocked sender did not close locally")
	}
	if f.count("QUIT")+f.count("RSET") != 0 {
		t.Fatal("blocked sender sent cleanup commands")
	}
}

func TestB2SenderBlockedBeforeCredentialsAndConnection(t *testing.T) {
	for _, flag := range []string{"", "false", "TRUE", " true "} {
		t.Run(fmt.Sprintf("flag_%q", flag), func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, flag)
			if sender, err := NewEmailSenderWithLocal("fixture@example.invalid"); sender != nil || !outboundpolicy.IsDisabled(err) {
				t.Fatal("local constructor reached credential lookup")
			}
			if _, err := PasswordPlainByEmail(context.Background(), "fixture@example.invalid"); !outboundpolicy.IsDisabled(err) {
				t.Fatal("credential accessor reached storage")
			}
			sender := &EmailSender{Host: "unresolvable.invalid", Port: "587"}
			if !outboundpolicy.IsDisabled(sender.Connect()) || !outboundpolicy.IsDisabled(sender.connectWithSSL()) {
				t.Fatal("connection gate missed")
			}
			if err := sender.Send(NewMessage("fixture", "synthetic"), []string{"recipient@example.invalid"}); !outboundpolicy.IsDisabled(err) {
				t.Fatal("direct send not blocked")
			}
		})
	}
}

func TestB2ConnectedSenderClosesWithoutCommands(t *testing.T) {
	for _, action := range []string{"connect", "send", "disconnect", "auth"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
			f := newB2Pipe(t, nil)
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
			var err error
			switch action {
			case "connect":
				err = f.sender.Connect()
			case "send":
				err = f.sender.Send(NewMessage("fixture", "synthetic"), []string{"recipient@example.invalid"})
			case "disconnect":
				err = f.sender.Disconnect()
			case "auth":
				err = f.sender.authenticateSMTP(f.sender.client, false)
			}
			if action != "disconnect" && !outboundpolicy.IsDisabled(err) {
				t.Fatalf("missing disabled result: %v", err)
			}
			requireB2Closed(t, f)
			if f.count("") != 0 {
				t.Fatal("connected fast path sent commands while blocked")
			}
		})
	}
}

func TestB2EnvelopeTransitionsDoNotProceedOrReconnect(t *testing.T) {
	for _, boundary := range []string{"MAIL", "RCPT", "DATA"} {
		t.Run(boundary, func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
			f := newB2Pipe(t, func(command string) string {
				if strings.HasPrefix(command, boundary) {
					_ = os.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
				}
				return ""
			})
			err := f.sender.Send(NewMessage("fixture", "synthetic"), []string{"recipient@example.invalid"})
			if err == nil || (outboundpolicy.IsDisabled(err) != (boundary != "DATA")) {
				t.Fatalf("incorrect pending/DATA classification: %v", err)
			}
			requireB2Closed(t, f)
			if boundary == "MAIL" && f.count("RCPT") != 0 {
				t.Fatal("RCPT sent after block")
			}
			if boundary != "DATA" && f.count("DATA") != 0 {
				t.Fatal("DATA sent after block")
			}
			if f.count("BODY")+f.count("ENDDATA") != 0 {
				t.Fatal("body/finalizer sent after block at354")
			}
		})
	}
}

func TestB2LoginStopsBeforeNextCredential(t *testing.T) {
	for _, boundary := range []string{"AUTH LOGIN", base64.StdEncoding.EncodeToString([]byte("fixture-user"))} {
		t.Run(fmt.Sprintf("after_%d_credentials", map[bool]int{true: 0, false: 1}[boundary == "AUTH LOGIN"]), func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
			f := newB2Pipe(t, func(command string) string {
				if command == boundary {
					_ = os.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
				}
				if command == base64.StdEncoding.EncodeToString([]byte("fixture-user")) {
					return "334 UGFzc3dvcmQ6"
				}
				return ""
			})
			f.sender.AuthMethod = "LOGIN"
			if err := f.sender.authenticateSMTP(f.sender.client, false); !outboundpolicy.IsDisabled(err) {
				t.Fatalf("auth transition not blocked: %v", err)
			}
			requireB2Closed(t, f)
			if f.count(base64.StdEncoding.EncodeToString([]byte("fixture-password"))) != 0 {
				t.Fatal("password sent after block")
			}
			if boundary == "AUTH LOGIN" && f.count(base64.StdEncoding.EncodeToString([]byte("fixture-user"))) != 0 {
				t.Fatal("username sent after block")
			}
		})
	}
}

func TestB2DataOutcomeNeverBecomesPending(t *testing.T) {
	for _, final := range []string{"250 accepted", "451 uncertain fixture result"} {
		t.Run(final[:3], func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
			f := newB2Pipe(t, func(command string) string {
				if command == "ENDDATA" {
					_ = os.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
					return final
				}
				return ""
			})
			err := f.sender.Send(NewMessage("fixture", "synthetic"), []string{"recipient@example.invalid"})
			if (err == nil) != (strings.HasPrefix(final, "250")) || outboundpolicy.IsDisabled(err) {
				t.Fatalf("completed/uncertain DATA reclassified: %v", err)
			}
			requireB2Closed(t, f)
			if f.count("DATA") != 1 || f.count("ENDDATA") != 1 {
				t.Fatal("DATA repeated or missing")
			}
		})
	}
}
