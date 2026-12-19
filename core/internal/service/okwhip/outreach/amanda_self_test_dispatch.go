package outreach

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

const AmandaSelfTestScopeEnv = "BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE"

// The server receives only the commitment at deployment. Never log this
// request or persist the salt, message, or a synthetic marketing consent.
type AmandaSelfTest struct {
	Salt            string   `json:"salt"`
	ExpiresAt       int64    `json:"expires_at"`
	Recipients      []string `json:"recipients"`
	Subject         string   `json:"subject"`
	Body            string   `json:"body"`
	Index           *int     `json:"index"`
	Confirmed       bool     `json:"confirmed"`
	CanaryReference string   `json:"canary_reference"`
	CanaryVerified  bool     `json:"canary_verified"`
}

func (in AmandaSelfTest) scope() string {
	raw := strings.Join([]string{"okwhip-amanda-test-v1", in.Salt, strconv.FormatInt(in.ExpiresAt, 10), strings.Join(in.Recipients, ","), in.Subject, in.Body}, "\n")
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:])
}

func (in AmandaSelfTest) authorizedScope(now time.Time) (string, error) {
	if !in.Confirmed || len(in.Recipients) != 5 || in.Index == nil || *in.Index < 0 || *in.Index >= len(in.Recipients) ||
		in.ExpiresAt <= now.Unix() || in.ExpiresAt > now.Add(24*time.Hour).Unix() {
		return "", ErrPreview
	}
	if *in.Index == 0 {
		if in.CanaryVerified || in.CanaryReference != "" {
			return "", ErrPreview
		}
	} else if !in.CanaryVerified || in.CanaryReference == "" {
		return "", ErrPreview
	}
	if len(in.Salt) != 64 || strings.ToLower(in.Salt) != in.Salt || in.Salt == strings.Repeat("0", 64) {
		return "", ErrPreview
	}
	if _, err := hex.DecodeString(in.Salt); err != nil {
		return "", ErrPreview
	}
	if !validText(in.Subject, 1, 160, false) || !validText(in.Body, 1, 32000, true) || len(in.Body) > 32000 ||
		strings.TrimSpace(in.Subject) != in.Subject || strings.TrimSpace(in.Body) != in.Body {
		return "", outreachsmtp.ErrMessage
	}
	seen := make(map[string]bool, 5)
	for _, email := range in.Recipients {
		key, err := suppression.Normalize("email", email)
		if err != nil || email != key || seen[key] || strings.Contains(email, ",") || !outreachsmtp.ValidAmandaRecipient(email) {
			return "", ErrSelection
		}
		seen[key] = true
	}
	scope := in.scope()
	if !hmac.Equal([]byte(scope), []byte(os.Getenv(AmandaSelfTestScopeEnv))) {
		return "", ErrPreview
	}
	return scope, nil
}

// Check the whole group on every click, including any opt-outs after the
// canary. A previous Resend self-test grants no permissions here.
func checkSelfTestGroup(ctx context.Context, db gdb.DB, tx gdb.TX, emails []string) error {
	blocked, err := suppression.GuardTx(ctx, tx, emails)
	if err != nil {
		return err
	}
	if len(blocked) > 0 {
		return ErrStopped
	}
	grants, err := bulkmail.LookupConsentTx(ctx, tx, emails)
	if err != nil {
		return err
	}
	history, err := bulkmail.LookupHistory(ctx, db, emails)
	if err != nil {
		return err
	}
	for _, email := range emails {
		if grants[email].State == bulkmail.ConsentStateRevoked || history[email].PendingOrUnknown {
			return ErrStopped
		}
	}

	// Keep honoring reported complaints and withdrawals even if someone
	// subsequently removed a corresponding suppression entry.
	row, err := tx.Ctx(ctx).GetOne(`WITH targets(email) AS (VALUES (?::text),(?::text),(?::text),(?::text),(?::text))
 SELECT 1 FROM okwhip_unsubscribe_audit a JOIN okwhip_unsubscribe_tokens t ON a.token_id=t.id
 JOIN targets x ON t.recipient=x.email
 UNION ALL
 SELECT 1 FROM okwhip_mail_feedback f JOIN okwhip_outreach_deliveries d ON d.reference=f.reference
 JOIN targets x ON d.email=x.email
 WHERE f.line='outreach' AND f.kind IN ('complaint','unsubscribe','hard_bounce')
 UNION ALL
 SELECT 1 FROM okwhip_mail_feedback f JOIN okwhip_mail_https_dispatch d ON f.reference=d.provider_id
 JOIN recipient_info r ON d.dispatch_key='campaign:'||r.task_id::text||':'||r.id::text
 JOIN targets x ON lower(trim(r.recipient))=x.email
 WHERE f.line='resend' AND f.kind IN ('complaint','unsubscribe','hard_bounce')
 LIMIT 1`, emails[0], emails[1], emails[2], emails[3], emails[4])
	if err != nil {
		return err
	}
	if !row.IsEmpty() {
		return ErrStopped
	}
	return nil
}

// The pacing lock held by transaction serializes this read and reserveAttempt.
// Any attempt, even a rejection or an earlier scope, consumes the address.
func (in AmandaSelfTest) checkSequence(ctx context.Context, tx gdb.TX, actor int64, scope, proof string) error {
	emails := in.Recipients
	rows, err := tx.Ctx(ctx).GetAll(`SELECT actor,email,reference,state,
 evidence->>'scope' AS scope,evidence->>'position' AS position,
 (evidence->'amanda_self_test'='true'::jsonb AND evidence->'reconciliation' IS NULL) AS direct_test
 FROM okwhip_outreach_deliveries WHERE mailbox=? AND email IN (?,?,?,?,?) ORDER BY id LIMIT 6`,
		outreachsmtp.AmandaEmail, emails[0], emails[1], emails[2], emails[3], emails[4])
	if err != nil {
		return err
	}
	if len(rows) != *in.Index {
		return ErrStopped
	}
	for i, row := range rows {
		ref := row["reference"].String()
		if !row["direct_test"].Bool() || row["actor"].Int64() != actor || row["state"].String() != "accepted" ||
			row["scope"].String() != scope || row["position"].String() != strconv.Itoa(i) || row["email"].String() != emails[i] ||
			ref != amandaReference(proof, i) || (i == 0 && in.CanaryReference != ref) {
			return ErrStopped
		}
	}
	return nil
}

func DispatchAmandaSelfTest(ctx context.Context, db gdb.DB, actor int64, in AmandaSelfTest) (AmandaReceipt, error) {
	return liveAmanda().dispatchSelfTest(ctx, db, actor, in)
}

func (s amandaService) dispatchSelfTest(ctx context.Context, db gdb.DB, actor int64, in AmandaSelfTest) (AmandaReceipt, error) {
	var empty AmandaReceipt
	scope, err := in.authorizedScope(s.now())
	if err != nil {
		return empty, err
	}
	index := *in.Index
	var msg outreachsmtp.Message
	var r Receipt
	err = s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.Enabled {
			return ErrPaused
		}
		if err := checkSelfTestGroup(ctx, db, tx, in.Recipients); err != nil {
			return err
		}
		proof := signReview([]byte(scope), "amanda-self-test", in.ExpiresAt)
		if proof == "" {
			return outreachsmtp.ErrCredential
		}
		if err := in.checkSequence(ctx, tx, actor, scope, proof); err != nil {
			return err
		}
		now := s.now().UTC()
		if now.Unix() >= in.ExpiresAt || now.Add(40*time.Second).Truncate(24*time.Hour) != a.now.Truncate(24*time.Hour) ||
			os.Getenv(AmandaSelfTestScopeEnv) != scope {
			return ErrPreview
		}
		evidence, err := json.Marshal(map[string]any{
			"amanda_self_test": true, "scope": scope, "position": index, "expires_at": in.ExpiresAt,
			"confirmed": in.Confirmed, "canary_reference": in.CanaryReference, "canary_verified": in.CanaryVerified,
		})
		if err != nil {
			return err
		}
		r = Receipt{Reference: amandaReference(proof, index), Mailbox: a.status.Sender, Name: a.box.name,
			Company: a.status.Company, PostalAddress: a.status.PostalAddress}
		email := in.Recipients[index]
		_, domain, _ := strings.Cut(email, "@")
		link, err := reserveAttempt(ctx, db, tx, r, email, domain, actor, now, 0, evidence)
		if err != nil {
			return err
		}
		msg = outreachsmtp.Message{Reference: r.Reference, Email: r.Mailbox, Name: r.Name, Credential: a.box.credential, To: email,
			Subject: in.Subject, Body: in.Body, Company: r.Company, PostalAddress: r.PostalAddress, UnsubscribeURL: link}
		return nil
	})
	if err != nil {
		return empty, safe(err)
	}
	done, _ := (service{send: s.send, now: s.now}).deliver(ctx, db, actor, r, msg)
	return AmandaReceipt{Recipient: msg.To, Reference: done.Reference, State: done.State}, nil
}
