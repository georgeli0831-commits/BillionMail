package brokerhttp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	smtpTarget  = "smtp.gmail.com:587"
	smtpSwitch  = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"
	smtpSecret  = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE"
	smtpUpgrade = "okwhip-smtp-v1"
)

// DialOutreachSMTP opens only the authenticated broker operation for Workspace.
// The broker cannot be selected by the caller. There is no direct fallback.
// The caller must perform end-to-end STARTTLS validation and authenticate.
func DialOutreachSMTP(ctx context.Context, network, address string) (net.Conn, error) {
	return dialOutreach(ctx, network, address, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

func dialOutreach(ctx context.Context, network, address string, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	if network != "tcp" || address != smtpTarget || !Enabled() || os.Getenv(smtpSwitch) != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED") != "true" || ctx.Err() != nil {
		return nil, ErrBroker
	}
	raw := os.Getenv("BILLIONMAIL_AI_BROKER_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || raw != "http://"+u.Host || u.Port() != "8088" {
		return nil, ErrBroker
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsPrivate() || u.Host != net.JoinHostPort(ip.String(), "8088") {
		return nil, ErrBroker
	}
	token, err := privateToken(os.Getenv(smtpSecret))
	if err != nil || token == strings.Repeat("0", 64) {
		return nil, ErrBroker
	}
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, ErrBroker
	}
	proof := strconv.FormatInt(time.Now().Unix(), 10) + "." + hex.EncodeToString(random[:])
	request := "POST /v1/outreach-smtp HTTP/1.1\r\nHost: okwhip-broker\r\nConnection: Upgrade\r\nUpgrade: " + smtpUpgrade +
		"\r\nContent-Length: 0\r\nAuthorization: HMAC " + proof + "." + smtpMAC(token, "open", proof) + "\r\n\r\n"
	expected := "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + smtpUpgrade +
		"\r\nX-OKWhip-Proof: " + smtpMAC(token, "ready", proof) + "\r\n\r\n"

	handshake, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, err := dial(handshake, "tcp", u.Host)
	if err != nil || conn == nil {
		return nil, ErrBroker
	}
	stop := context.AfterFunc(handshake, func() { _ = conn.Close() })
	defer stop()
	accepted := false
	defer func() {
		if !accepted {
			_ = conn.Close()
		}
	}()
	deadline, _ := handshake.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return nil, ErrBroker
	}
	if n, err := io.WriteString(conn, request); err != nil || n != len(request) {
		return nil, ErrBroker
	}
	// Read exactly the fixed authenticated upgrade and leave the SMTP greeting
	// intact, even if it arrived in the same packet as the response.
	response := make([]byte, len(expected))
	if _, err := io.ReadFull(conn, response); err != nil || !hmac.Equal(response, []byte(expected)) ||
		!stop() || handshake.Err() != nil || conn.SetDeadline(time.Time{}) != nil {
		return nil, ErrBroker
	}
	accepted = true
	return conn, nil
}

func smtpMAC(token, direction, proof string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = io.WriteString(mac, smtpUpgrade+"\n"+smtpTarget+"\n"+direction+"\n"+proof)
	return hex.EncodeToString(mac.Sum(nil))
}
