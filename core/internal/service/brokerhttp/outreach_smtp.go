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
	smtpTarget    = "smtp.gmail.com:587"
	aliSMTP       = "smtp.qiye.aliyun.com:465"
	aliIMAP       = "imap.qiye.aliyun.com:993"
	aliMailSwitch = "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED"
	smtpSwitch    = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"
	smtpSecret    = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE"
)

// DialOutreachSMTP opens the approved submission endpoint via the private broker.
// The sender must verify TLS end to end (STARTTLS on Gmail, implicit TLS on AliMail).
func DialOutreachSMTP(ctx context.Context, network, address string) (net.Conn, error) {
	return dialOutreach(ctx, network, address, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

// DialAmanda only opens the signed submission route, never the login probe.
func DialAmanda(ctx context.Context, network, address string) (net.Conn, error) {
	return dialAmanda(ctx, network, address, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

const amandaSwitch = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"

func dialAmanda(ctx context.Context, network, address string, dial mailDial) (net.Conn, error) {
	if address != aliSMTP || os.Getenv(amandaSwitch) != "true" || os.Getenv(aliMailSwitch) != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED") == "true" || os.Getenv("OKWHIP_AB_TEST_RECIPIENTS") != "" {
		return nil, ErrBroker
	}
	return aliSubmitRoute.open(ctx, network, dial)
}

// DialMailbox is for AliMail credential checks and read-only IMAP. The caller
// must establish verified implicit TLS before authentication. The broker cannot
// see application commands, so all submission code must use a dedicated submission route.
func DialMailbox(ctx context.Context, network, address string) (net.Conn, error) {
	return dialMailbox(ctx, network, address, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

type mailDial func(context.Context, string, string) (net.Conn, error)

func dialOutreach(ctx context.Context, network, address string, dial mailDial) (net.Conn, error) {
	if os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED") != "true" || os.Getenv(amandaSwitch) == "true" {
		return nil, ErrBroker
	}
	switch address {
	case smtpTarget:
		return gmailRoute.open(ctx, network, dial)
	case aliSMTP:
		if os.Getenv(aliMailSwitch) != "true" {
			return nil, ErrBroker
		}
		return aliSubmitRoute.open(ctx, network, dial)
	default:
		return nil, ErrBroker
	}
}

func dialMailbox(ctx context.Context, network, address string, dial mailDial) (net.Conn, error) {
	if os.Getenv(aliMailSwitch) != "true" {
		return nil, ErrBroker
	}
	switch address {
	case aliSMTP:
		return aliSMTPRoute.open(ctx, network, dial)
	case aliIMAP:
		return aliIMAPRoute.open(ctx, network, dial)
	default:
		return nil, ErrBroker
	}
}

type mailRoute struct {
	address, path, upgrade string
}

var (
	gmailRoute = mailRoute{smtpTarget, "/v1/outreach-smtp", "okwhip-smtp-v1"}
	// Distinguish submission from credential checks even on the same endpoint.
	aliSubmitRoute = mailRoute{aliSMTP, "/v1/alimail-submit", "okwhip-alimail-submit-v1"}
	aliSMTPRoute   = mailRoute{aliSMTP, "/v1/alimail-smtp", "okwhip-alimail-smtp-v1"}
	aliIMAPRoute   = mailRoute{aliIMAP, "/v1/alimail-imap", "okwhip-alimail-imap-v1"}
)

func (route mailRoute) open(ctx context.Context, network string, dial mailDial) (net.Conn, error) {
	if network != "tcp" || !Enabled() || os.Getenv(smtpSwitch) != "true" || ctx.Err() != nil {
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
	request := "POST " + route.path + " HTTP/1.1\r\nHost: okwhip-broker\r\nConnection: Upgrade\r\nUpgrade: " + route.upgrade +
		"\r\nContent-Length: 0\r\nAuthorization: HMAC " + proof + "." + route.mac(token, "open", proof) + "\r\n\r\n"
	expected := "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + route.upgrade +
		"\r\nX-OKWhip-Proof: " + route.mac(token, "ready", proof) + "\r\n\r\n"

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

func (route mailRoute) mac(token, direction, proof string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = io.WriteString(mac, route.upgrade+"\n"+route.address+"\n"+direction+"\n"+proof)
	return hex.EncodeToString(mac.Sum(nil))
}
