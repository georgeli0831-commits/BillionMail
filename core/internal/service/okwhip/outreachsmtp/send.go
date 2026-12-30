package outreachsmtp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	EnabledEnv = "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED"
	host       = "smtp.gmail.com"
	Endpoint   = host + ":587"
)

var (
	ErrDisabled          = errors.New("开发邮箱通道未启用或缺少代理及退订保护")
	ErrTransport         = errors.New("开发邮箱安全连接或投递失败")
	ErrAuth              = errors.New("开发邮箱认证失败，已停止本次投递")
	ErrRejected          = errors.New("开发邮件未获服务器受理")
	ErrRecipientRejected = errors.New("阿里邮箱未受理此收件人的邮件")
	ErrAliFrequency      = errors.New("阿里邮箱限制了发送频率，请先核对退信和发送间隔")
	ErrAliSpam           = errors.New("阿里邮箱反垃圾系统拦截了邮件，请先核对内容和发送方式")
	ErrHardBounce        = errors.New("收件地址已被服务器明确判定为无效，已加入全局禁发")
	ErrUnknown           = errors.New("开发邮件受理状态不明，请核对后再处理，勿自动重发")
)

func enabled() bool {
	return os.Getenv(EnabledEnv) == "true" && os.Getenv(AmandaEnabledEnv) != "true" && protected()
}

func protected() bool {
	return os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" &&
		os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") == "true" &&
		os.Getenv("BILLIONMAIL_OKWHIP_U2_ENABLED") == "true" &&
		strings.TrimSuffix(os.Getenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN"), "/") == u2Origin &&
		os.Getenv("OKWHIP_AB_TEST_RECIPIENTS") == ""
}

// Send requires the dedicated broker's authenticated dial function. There
// is no default dialer, alternative provider, anonymous mode or auto-retry.
// A nil result means the SMTP server accepted DATA, not inbox delivery.
// Pause the identity on ErrAuth. Reconcile ErrUnknown before any retry.
func Send(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), msg Message) error {
	return send(ctx, dial, msg, nil)
}

// roots is supplied only by local protocol tests. Send uses system trust.
func send(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), msg Message, roots *x509.CertPool) error {
	if dial == nil || !enabled() {
		return ErrDisabled
	}
	return sendEnvelope(ctx, dial, msg, roots, false)
}

func sendEnvelope(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), msg Message, roots *x509.CertPool, amanda bool) error {
	data, err := renderEnvelope(msg, amanda)
	if err != nil {
		return err
	}
	return withSMTP(ctx, dial, msg.Email, msg.Credential, roots, func(ctx context.Context, c *smtp.Client) error {
		return submit(ctx, c, msg, data)
	})
}

func withSMTP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string, roots *x509.CertPool, action func(context.Context, *smtp.Client) error) error {
	ali := ProviderOf(credential) == ProviderAliyun
	target, server := Endpoint, host
	if ali {
		if os.Getenv(AliEnabledEnv) != "true" {
			return ErrDisabled
		}
		target, server = AliSMTPAddress, aliSMTPHost
	}
	secret, err := openCredential(email, credential)
	if err != nil {
		return err
	}
	defer clear(secret)
	return verifiedSMTP(ctx, dial, target, server, email, secret, roots, action)
}

// The two implicit TLS submission routes share the verified SMTP protocol,
// but each caller selects its fixed server and loads its own credentials.
func verifiedSMTP(ctx context.Context, dial DialContext, target, server, email string, secret []byte, roots *x509.CertPool, action func(context.Context, *smtp.Client) error) error {
	implicit := server == aliSMTPHost || server == directMailHost
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return ErrTransport
	}
	conn, err := dial(ctx, "tcp", target)
	if err != nil || conn == nil {
		return ErrTransport
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return ErrTransport
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	// Never surface peer-supplied diagnostics. Even a negative SMTP reply
	// can contain the original AUTH payload, recipient or unsubscribe URL.
	config := &tls.Config{ServerName: server, MinVersion: tls.VersionTLS12, RootCAs: roots}
	var transport net.Conn = conn
	if implicit {
		// Port 465 is encrypted before even the server greeting.
		secure := tls.Client(conn, config)
		if secure.HandshakeContext(ctx) != nil {
			return ErrTransport
		}
		transport = secure
	}
	client, err := smtp.NewClient(transport, server)
	if err == nil {
		err = client.Hello(Domain)
	}
	if err != nil {
		// A cleartext greeting cannot supply provider policy evidence.
		if !implicit {
			return ErrTransport
		}
		return rejection(err, ErrTransport, false)
	}
	if !implicit {
		if ok, _ := client.Extension("STARTTLS"); !ok || client.StartTLS(config) != nil {
			return ErrTransport
		}
	}
	state, ok := client.TLSConnectionState()
	if !ok || !state.HandshakeComplete || len(state.VerifiedChains) == 0 {
		return ErrTransport
	}
	// Only trust capabilities from the verified TLS session.
	supported, methods := client.Extension("AUTH")
	if !supported {
		return ErrAuth
	}
	var auth smtp.Auth
	available := strings.Fields(strings.ToUpper(methods))
	switch {
	case slices.Contains(available, "PLAIN"):
		auth = smtp.PlainAuth("", email, string(secret), server)
	case server == directMailHost && slices.Contains(available, "LOGIN"):
		auth = &directMailLogin{aliLogin{email: email, password: secret}}
	case server == aliSMTPHost && slices.Contains(available, "LOGIN"):
		auth = &aliLogin{email: email, password: secret}
	default:
		return ErrAuth
	}
	if err = client.Auth(auth); err != nil {
		if limited := aliSMTPPolicy(err); limited != nil {
			return limited
		}
		return ErrAuth
	}
	clear(secret)
	return action(ctx, client)
}

func submit(ctx context.Context, client *smtp.Client, msg Message, data []byte) error {
	if ctx.Err() != nil {
		return ErrTransport
	}
	if err := client.Mail(msg.Email); err != nil {
		return rejection(err, ErrTransport, false)
	}
	if err := client.Rcpt(msg.To); err != nil {
		if ProviderOf(msg.Credential) == ProviderAliyun {
			return aliRecipientRejection(err)
		}
		return rejection(err, ErrTransport, true)
	}
	w, err := client.Data()
	if err != nil {
		return rejection(err, ErrTransport, false)
	}
	if n, err := w.Write(data); err != nil || n != len(data) {
		// Do not close DATA on a partial write, as that could submit it.
		return ErrUnknown
	}
	if err = w.Close(); err != nil {
		return rejection(err, ErrUnknown, false)
	}
	// DATA is accepted. A later disconnect must not cause a duplicate.
	_ = client.Quit()
	return nil
}

var (
	aliSenderIssue = regexp.MustCompile(`(?i)\b(?:eso_\w+|sender|sending|auth(?:entication)?|relay|spam|policy|account|` +
		`blacklist(?:ed)?|blocklist(?:ed)?|rate[ -]?limit\w*|too many|(?:daily|send) (?:limit|quota))\b|发件|频率|限流|反垃圾|认证|账号`)
	aliMailboxIssue = regexp.MustCompile(`(?i)\b(?:(?:mailbox|recipient) (?:is )?(?:full|over quota|quota exceeded|temporarily unavailable|not found|disabled)|` +
		`(?:invalid|unknown) recipient|no such (?:user|mailbox)|user unknown|bad destination mailbox address syntax)\b|邮箱已满|收件(?:人|地址)(?:不存在|无效|暂时不可用)`)
	aliPersonalRefusal = regexp.MustCompile(`(?i)\b(?:(?:refused|rejected|blocked) by (?:the )?recipient|` +
		`recipient (?:has )?(?:refused|rejected|declined) (?:the |this )?(?:message|mail))\b|收件(?:人|方)拒(?:收|绝)`)
)

// Only a negative RCPT response can establish an individual refusal.
// Preserve policy and authentication failures even if a conflicting status
// mentions the destination. Never suppress on free-form text alone.
func aliRecipientRejection(err error) error {
	result := rejection(err, ErrTransport, true)
	if result != ErrRejected && result != ErrHardBounce {
		return result
	}
	var reply *textproto.Error
	if !errors.As(err, &reply) {
		return result
	}
	switch reply.Code {
	case 530, 534, 535, 538:
		return ErrAuth
	case 450, 451, 452, 501, 550, 551, 552, 553, 554:
	default:
		return ErrRejected
	}
	// Do not interpret an echoed address as part of the diagnostic.
	fields := strings.Fields(aliEchoedAddress.ReplaceAllString(reply.Msg, " "))
	text := strings.Join(fields, " ")
	if len(fields) == 0 || aliSenderIssue.MatchString(text) {
		return ErrRejected
	}
	if result == ErrHardBounce {
		return result
	}
	status := fields[0]
	if enhancedStatus.MatchString(status) {
		if int(status[0]-'0') != reply.Code/100 {
			return ErrRejected
		}
		switch status {
		case "4.1.1", "4.1.2", "4.1.3", "4.1.4", "4.1.6", "5.1.3", "5.1.4",
			"4.2.1", "4.2.2", "5.2.1", "5.2.2":
			return ErrRecipientRejected
		case "4.0.0", "5.0.0", "4.1.0", "5.1.0", "4.2.0", "5.2.0":
			// Generic status codes require explicit recipient evidence below.
		case "5.7.1", "4.7.1":
			if aliPersonalRefusal.MatchString(text) {
				return ErrRecipientRejected
			}
			return ErrRejected
		default:
			return ErrRejected
		}
	}
	if aliMailboxIssue.MatchString(text) || aliPersonalRefusal.MatchString(text) {
		return ErrRecipientRejected
	}
	return ErrRejected
}

// Only explicit permanent destination failures at RCPT are address evidence.
// A bare 550, a policy block, a sender failure or a DATA rejection is not.
func invalidDestination(err error) bool {
	var reply *textproto.Error
	if !errors.As(err, &reply) || reply.Code < 500 || reply.Code >= 600 {
		return false
	}
	fields := strings.Fields(reply.Msg)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "5.1.1", "5.1.2", "5.1.6":
		return true
	}
	return false
}

func aliSMTPPolicy(err error) error {
	var reply *textproto.Error
	if !errors.As(err, &reply) || reply.Code < 400 || reply.Code >= 600 {
		return nil
	}
	switch aliPolicyCode(reply.Msg) {
	case "ali_frequency":
		return ErrAliFrequency
	case "ali_spam":
		return ErrAliSpam
	}
	return nil
}

// Return only fixed labels from a negative SMTP response. A policy block
// takes precedence over an address code, even during RCPT. Never promote
// an ambiguous disconnect after DATA to a definite rejection.
func rejection(err, fallback error, rcpt bool) error {
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 400 && reply.Code < 600 {
		if limited := aliSMTPPolicy(err); limited != nil {
			return limited
		}
		if rcpt && invalidDestination(err) {
			return ErrHardBounce
		}
		return ErrRejected
	}
	return fallback
}
