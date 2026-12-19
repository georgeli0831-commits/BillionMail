package mailhealth

import (
	"context"
	"errors"
	"os"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

type Account struct {
	Email string `json:"email"`
}
type Connection struct {
	SMTP bool `json:"smtp_ok"`
	IMAP bool `json:"imap_ok"`
}
type SyncResult struct {
	Scanned int `json:"scanned"`
	Matched int `json:"matched"`
}

var ErrConnection = errors.New("阿里邮箱连接失败，请检查客户端安全密码、IMAP 权限和代理设置")

func mailboxEnabled() bool {
	return os.Getenv(outreachsmtp.AliEnabledEnv) == "true" && brokerhttp.Enabled() &&
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") == "true" &&
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE") != "" && outreachsmtp.KeyReady()
}

// Only the authenticated admin endpoints call this. Network probes never
// accept a host, credentials, recipient, or message content from the request.
func credential(ctx context.Context, db gdb.DB, actor int64, in Account) (string, error) {
	if actor <= 0 || db == nil || outreachsmtp.ValidateIdentity(in.Email, "User") != nil {
		return "", ErrInvalid
	}
	if !mailboxEnabled() {
		return "", ErrConnection
	}
	row, err := db.GetOne(ctx, "SELECT credential FROM okwhip_outreach_mailboxes WHERE email=? AND NOT active", in.Email)
	if err != nil {
		return "", err
	}
	secret := row["credential"].String()
	if outreachsmtp.ProviderOf(secret) != outreachsmtp.ProviderAliyun || outreachsmtp.CheckCredential(in.Email, secret) != nil {
		return "", ErrInvalid
	}
	return secret, nil
}
func CheckMailbox(ctx context.Context, db gdb.DB, actor int64, in Account) (out Connection, err error) {
	sealed, err := credential(ctx, db, actor, in)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 38*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() { done <- outreachsmtp.CheckSMTP(ctx, brokerhttp.DialMailbox, in.Email, sealed) == nil }()
	_, imapErr := outreachsmtp.ReadInbox(ctx, brokerhttp.DialMailbox, in.Email, sealed, false)
	out.IMAP = imapErr == nil
	out.SMTP = <-done
	return out, nil
}
func SyncReplies(ctx context.Context, db gdb.DB, actor int64, in Account) (out SyncResult, err error) {
	sealed, err := credential(ctx, db, actor, in)
	if err != nil {
		return out, err
	}
	inbox, err := outreachsmtp.ReadInbox(ctx, brokerhttp.DialMailbox, in.Email, sealed, true)
	if err != nil {
		return out, ErrConnection
	}
	return matchReplies(ctx, db, actor, in.Email, sealed, inbox)
}

// No network access while holding policy locks. Bind replies to the original
// receipt, recipient and receiving mailbox, never the subject or display name.
// Use the existing feedback ledger so a reply prevents subsequent follow-ups.
func matchReplies(ctx context.Context, db gdb.DB, actor int64, box, sealed string, inbox outreachsmtp.Inbox) (SyncResult, error) {
	result := SyncResult{Scanned: inbox.Scanned}
	if len(inbox.Candidates) == 0 {
		return result, nil
	}
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		row, err := tx.Ctx(ctx).GetOne("SELECT credential FROM okwhip_outreach_mailboxes WHERE email=? AND NOT active FOR UPDATE", box)
		if err != nil {
			return err
		}
		if row.IsEmpty() || row["credential"].String() != sealed {
			return ErrInvalid
		}
		now := time.Now().Unix()
		for _, candidate := range inbox.Candidates {
			entry, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 SELECT 'outreach',reference,'reply',mailbox,?,? FROM okwhip_outreach_deliveries
 WHERE reference=? AND mailbox=? AND email=? AND state='accepted'
 ON CONFLICT(line,reference,kind) DO NOTHING RETURNING id`, now, actor, candidate.Reference, box, candidate.Sender)
			if err != nil {
				return err
			}
			if !entry.IsEmpty() {
				result.Matched++
			}
		}
		return nil
	})
	if err != nil {
		return SyncResult{}, err
	}
	return result, nil
}
