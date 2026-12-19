package brokerhttp

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func configureSMTP(t *testing.T) string {
	t.Helper()
	token := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "smtp")
	if err := os.WriteFile(path, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(smtpSecret, path)
	t.Setenv(smtpSwitch, "true")
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED", "true")
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "http://172.29.253.13:8088")
	return token
}

func TestSMTPRefusesBeforeDial(t *testing.T) {
	configureSMTP(t)
	never := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("closed broker operation dialed")
		return nil, nil
	}
	assertClosed := func(ctx context.Context, network, target string) {
		t.Helper()
		if c, err := dialOutreach(ctx, network, target, never); c != nil || err != ErrBroker {
			t.Fatal("expected fail-closed")
		}
	}
	ctx := context.Background()
	for _, target := range []string{"smtp.gmail.com:25", "smtp.gmail.com:465", "smtp.gmail.com:587/", "SMTP.GMAIL.COM:587", "127.0.0.1:587", "smtp.gmail.com.example:587", "smtp.gmail.com:587\r\nTarget: other"} {
		assertClosed(ctx, "tcp", target)
	}
	assertClosed(ctx, "udp", smtpTarget)
	closed, cancel := context.WithCancel(ctx)
	cancel()
	assertClosed(closed, "tcp", smtpTarget)
	for _, key := range []string{smtpSecret, smtpSwitch, "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED"} {
		t.Run(key, func(t *testing.T) { t.Setenv(key, ""); assertClosed(ctx, "tcp", smtpTarget) })
	}
	for _, invalid := range []string{"https://172.29.253.13:8088", "http://172.29.253.13:8088/", "http://172.29.253.13:8088?x", "http://8.8.8.8:8088", "http://user@172.29.253.13:8088", "http://localhost:8088", "http://127.0.0.1:8088", "http://172.29.253.13:8080"} {
		t.Setenv("BILLIONMAIL_AI_BROKER_URL", invalid)
		assertClosed(ctx, "tcp", smtpTarget)
	}
}

func TestSMTPProofVectors(t *testing.T) {
	proof := "1700000000." + strings.Repeat("b", 48)
	token := strings.Repeat("a", 64)
	for _, vector := range []struct {
		route       mailRoute
		open, ready string
	}{
		{gmailRoute, "a2f90e6cac0ed6529b79fd41642240ee1e358fbdd87655c6dc0e84aa64583ca0", "5bb6df5bbd5d40ca9f4641a0e7e17f10a93a3d762bd83af9d42e49ae2a2b7711"},
		{aliSMTPRoute, "25d6007ef754f9549fbc59ad750b2ed500b5bb71334d93f0187a9eaa0c33ab03", "cc6b239e03d3508528d57fa838feee0e4555ef853c15cee8f32555be4a9ea6cf"},
		{aliIMAPRoute, "c627ceddbd05c99de293a91a9659924e3d53c707ec70bdcf5421a0ced2a4c74d", "b887657f5fd2c6e8aed9ca7d0d7c94c5b4bf0356c046e6562bcc4d54b7f46c55"},
		{aliSubmitRoute, "953f3b709ed6c044ef97a581b1976e6731d3f5d572a7750abd2c8bc4a6845996", "442aa76617a1a0efa2cb6075dc741f4deadb4143106017ac845aa4784936fa70"},
	} {
		if vector.route.mac(token, "open", proof) != vector.open || vector.route.mac(token, "ready", proof) != vector.ready {
			t.Fatalf("%s Python broker wire protocol mismatch", vector.route.path)
		}
	}
}

type testMailOperation func(context.Context, string, string, mailDial) (net.Conn, error)

func TestAliMailRestrictions(t *testing.T) {
	configureSMTP(t)
	t.Setenv(aliMailSwitch, "true")
	reject := func(operation testMailOperation, network, target string) {
		t.Helper()
		c, err := operation(context.Background(), network, target, func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("closed operation dialed")
			return nil, nil
		})
		if c != nil || err != ErrBroker {
			t.Fatal("expected fail-closed")
		}
	}
	reject(dialMailbox, "tcp", smtpTarget)
	reject(dialOutreach, "tcp", aliIMAP)
	reject(dialMailbox, "udp", aliIMAP)
	for _, target := range []string{"smtp.qiye.aliyun.com:587", "imap.qiye.aliyun.com:143", "smtp.qiye.aliyun.com:993", "imap.qiye.aliyun.com:465", "imap.qiye.aliyun.com.example:993", "imap.qiye.aliyun.com:993\r\n", "127.0.0.1:465"} {
		reject(dialMailbox, "tcp", target)
		reject(dialOutreach, "tcp", target)
	}
	for _, key := range []string{aliMailSwitch, smtpSecret, smtpSwitch, "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			reject(dialMailbox, "tcp", aliIMAP)
			reject(dialMailbox, "tcp", aliSMTP)
			reject(dialOutreach, "tcp", aliSMTP)
		})
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED", "")
	reject(dialOutreach, "tcp", aliSMTP)
}

func TestSMTPBrokerProofAndGreeting(t *testing.T) {
	runMailProof(t, configureSMTP(t), gmailRoute, dialOutreach)
}

func TestAliMailBrokerProof(t *testing.T) {
	t.Setenv(aliMailSwitch, "true")
	token := configureSMTP(t)
	t.Run("send", func(t *testing.T) { runMailProof(t, token, aliSubmitRoute, dialOutreach) })
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED", "")
	t.Run("check", func(t *testing.T) { runMailProof(t, token, aliSMTPRoute, dialMailbox) })
	t.Run("imap", func(t *testing.T) { runMailProof(t, token, aliIMAPRoute, dialMailbox) })
}

func runMailProof(t *testing.T, token string, route mailRoute, operation testMailOperation) {
	for _, mode := range []string{"denied", "invalid-proof", "wrong-route", "success", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			client, peer := net.Pipe()
			defer peer.Close()
			defer client.Close()
			done := make(chan bool, 1)
			go func() {
				defer peer.Close()
				request, err := http.ReadRequest(bufio.NewReader(peer))
				if err != nil || request.Method != "POST" || request.RequestURI != route.path || request.Host != "okwhip-broker" ||
					request.Header.Get("Connection") != "Upgrade" || request.Header.Get("Upgrade") != route.upgrade ||
					request.ContentLength != 0 || request.Header.Get("Content-Length") != "0" {
					done <- false
					return
				}
				raw := request.Header.Get("Authorization")
				parts := strings.Split(strings.TrimPrefix(raw, "HMAC "), ".")
				if len(parts) != 3 || len(parts[1]) != 48 || strings.Contains(raw, token) {
					done <- false
					return
				}
				proof := parts[0] + "." + parts[1]
				if parts[2] != route.mac(token, "open", proof) {
					done <- false
					return
				}
				done <- true
				switch mode {
				case "canceled":
					cancel()
					return
				case "denied":
					_, _ = io.WriteString(peer, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
					return
				}
				signature := route.mac(token, "ready", proof)
				if mode == "invalid-proof" {
					signature = parts[2]
				} else if mode == "wrong-route" {
					other := aliSubmitRoute
					if route == other {
						other = aliSMTPRoute
					}
					signature = other.mac(token, "ready", proof)
				}
				_, _ = io.WriteString(peer, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+route.upgrade+"\r\nX-OKWhip-Proof: "+signature+"\r\n\r\n220 ready\r\n")
			}()
			c, err := operation(ctx, "tcp", route.address, func(ctx context.Context, n, target string) (net.Conn, error) {
				if n != "tcp" || target != "172.29.253.13:8088" {
					t.Fatal("direct SMTP or wrong broker address")
				}
				return client, nil
			})
			if !<-done {
				t.Fatal("invalid broker request")
			}
			if mode != "success" {
				if c != nil || err != ErrBroker {
					t.Fatal("invalid broker accepted")
				}
				return
			}
			if err != nil || c == nil {
				t.Fatal("expected upgrade")
			}
			greeting, err := bufio.NewReader(c).ReadString('\n')
			if err != nil || greeting != "220 ready\r\n" {
				t.Fatal("read-ahead lost SMTP greeting")
			}
		})
	}
}
