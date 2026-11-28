package batch_mail

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/mail"
	"os"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/mail_service"
	"github.com/emersion/go-msgauth/dkim"
)

// Capture the bytes accepted by the real EmailSender transport, entirely on
// loopback. Keys and DNS records exist only in memory for the synthetic proof.
func u2SMTP(t *testing.T) (func(string) (*mail_service.EmailSender, error), <-chan []byte) {
	return u2SMTPResponse(t, "250 accepted\r\n")
}

func u2SMTPResponse(t *testing.T, dataResponse string) (func(string) (*mail_service.EmailSender, error), <-chan []byte) {
	return u2SMTPFlow(t, dataResponse, nil)
}

func u2SMTPFlow(t *testing.T, dataResponse string, afterDATA func()) (func(string) (*mail_service.EmailSender, error), <-chan []byte) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	messages := make(chan []byte, 20)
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
						var raw bytes.Buffer
						for {
							line, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							if line == ".\r\n" {
								break
							}
							raw.WriteString(strings.TrimPrefix(line, "."))
						}
						messages <- raw.Bytes()
						if afterDATA != nil {
							afterDATA()
						}
						if dataResponse == "" {
							return
						} // disconnect after receiving DATA
						fmt.Fprint(conn, dataResponse)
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
	}, messages
}

func receivedU2(t *testing.T, messages <-chan []byte) []byte {
	t.Helper()
	select {
	case raw := <-messages:
		return raw
	case <-time.After(5 * time.Second):
		t.Fatal("missing loopback SMTP message")
		return nil
	}
}

func assertOneClickRaw(t *testing.T, raw []byte, enabled bool) string {
	t.Helper()
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	urls := parsed.Header["List-Unsubscribe"]
	posts := parsed.Header["List-Unsubscribe-Post"]
	if !enabled {
		if len(urls) != 0 || len(posts) != 0 {
			t.Fatal("exempt/off message acquired one-click headers")
		}
		return ""
	}
	if len(urls) != 1 || len(posts) != 1 || posts[0] != "List-Unsubscribe=One-Click" {
		t.Fatal("invalid RFC8058 headers", urls, posts)
	}
	if !strings.HasPrefix(urls[0], "<https://unsubscribe.example.invalid/api/okwhip/unsubscribe?token=") || !strings.HasSuffix(urls[0], ">") || strings.Contains(urls[0], ",") {
		t.Fatal("header is not one direct trusted HTTPS URL")
	}
	return strings.Trim(urls[0], "<>")
}

func assertSyntheticDKIM(t *testing.T, raw []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	options := &dkim.SignOptions{Domain: "example.invalid", Selector: "synthetic", Signer: key, HeaderKeys: []string{"From", "To", "Subject", "List-Unsubscribe", "List-Unsubscribe-Post"}}
	var signed bytes.Buffer
	if err = dkim.Sign(&signed, bytes.NewReader(raw), options); err != nil {
		t.Fatal(err)
	}
	publicKey, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(raw []byte) bool {
		verifications, err := dkim.VerifyWithOptions(bytes.NewReader(raw), &dkim.VerifyOptions{LookupTXT: func(domain string) ([]string, error) {
			if domain != "synthetic._domainkey.example.invalid" {
				return nil, fmt.Errorf("unexpected synthetic query")
			}
			return []string{"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(publicKey)}, nil
		}})
		return err == nil && len(verifications) == 1 && verifications[0].Err == nil
	}
	message, err := mail.ReadMessage(bytes.NewReader(signed.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	signature := strings.ReplaceAll(message.Header.Get("DKIM-Signature"), " ", "")
	if !strings.Contains(strings.ToLower(signature), "list-unsubscribe:list-unsubscribe-post") {
		t.Fatal("both headers missing from DKIM h=")
	}
	if !verify(signed.Bytes()) {
		t.Fatal("synthetic signature failed offline verification")
	}
	for _, change := range [][2]string{{"List-Unsubscribe: <https://", "List-Unsubscribe: <http://"}, {"List-Unsubscribe-Post: List-Unsubscribe=One-Click", "List-Unsubscribe-Post: List-Unsubscribe=Changed"}} {
		mutated := bytes.Replace(signed.Bytes(), []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(mutated, signed.Bytes()) || verify(mutated) {
			t.Fatal("mutating signed one-click header did not invalidate DKIM")
		}
	}
	// The deployed signing configuration already includes both fields; this is a
	// separate source assertion, not a claim that production Rspamd was exercised.
	config, err := os.ReadFile("../mail_service/fix.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(config, []byte(":list-unsubscribe:")) || !bytes.Contains(config, []byte(":list-unsubscribe-post:")) {
		t.Fatal("Rspamd configuration omits one-click headers")
	}
}
