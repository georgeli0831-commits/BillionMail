package outreach

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func synthetic(t *testing.T) Input {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv(outreachsmtp.KeyEnv, base64.StdEncoding.EncodeToString(key))
	return Input{Candidate: outreachpolicy.Candidate{Basis: outreachpolicy.PublicBusinessContact, Email: "Buyer@West.Example.com", Country: "US", State: "NY", Category: "Catering", Verified: true, SourceURL: "https://example.com/contact"},
		Subject: "Kitchen supply request", Body: "Hello. Here is the information you requested."}
}

func TestPreviewBindsAllReviewedFields(t *testing.T) {
	in := synthetic(t)
	now := time.Unix(1735689600, 0)
	box := mailbox{credential: "sealed", limits: outreachpolicy.DefaultLimits()}
	grant := bulkmail.Consent{OccurredAt: 1}
	r := Receipt{State: "preview", ExpiresAt: now.Add(lifetime).Unix(), Step: 1}
	token := fingerprint(1, in, r, box, grant)
	if strings.Contains(token, "sealed") {
		t.Fatal("fingerprint leaked credential")
	}
	if _, err := proofExpiry(token, now); err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []time.Time{now.Add(lifetime), now.Add(-time.Second)} {
		if _, err := proofExpiry(token, stamp); err != ErrPreview {
			t.Fatal("expired or future fingerprint accepted")
		}
	}
	in.Fingerprint = token
	in.Confirmed = true
	if fingerprint(1, in, r, box, grant) != token {
		t.Fatal("confirmation altered signed fields")
	}
	changed := in
	changed.Body += " altered"
	changedBox := box
	changedBox.credential = "rotated"
	changedReceipt := r
	changedReceipt.Company = "Changed LLC"
	for _, other := range []string{
		fingerprint(2, in, r, box, grant), fingerprint(1, changed, r, box, grant), fingerprint(1, in, r, changedBox, grant),
		fingerprint(1, in, r, box, bulkmail.Consent{OccurredAt: 2}), fingerprint(1, in, changedReceipt, box, grant),
	} {
		if bytes.Equal([]byte(token), []byte(other)) {
			t.Fatal("preview authorized different inputs")
		}
	}
	t.Setenv(outreachsmtp.KeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{27}, 32)))
	if next := fingerprint(1, in, r, box, grant); next == "" || next == token {
		t.Fatal("preview survived key rotation")
	}
	t.Setenv(outreachsmtp.KeyEnv, "")
	if fingerprint(1, in, r, box, grant) != "" {
		t.Fatal("unsigned preview accepted with missing key")
	}
}

func TestErrorsStayPrivateAndConfirmationRequired(t *testing.T) {
	in := synthetic(t)
	if _, err := Dispatch(context.Background(), nil, 0, in); err != ErrPreview {
		t.Fatal("anonymous dispatch accepted")
	}
	if _, err := Preview(context.Background(), nil, 1, in); err != ErrPreview {
		t.Fatal("nil database accepted")
	}
	if PublicError(errors.New("secret detail")) != ErrUnavailable.Error() {
		t.Fatal("database detail exposed")
	}
	if PublicError(fmt.Errorf("secret: %w", outreachsmtp.ErrAuth)) != outreachsmtp.ErrAuth.Error() {
		t.Fatal("SMTP detail exposed")
	}
	in.Subject += "\r\nBcc: hidden@example.org"
	if _, _, err := validate(in); err != outreachsmtp.ErrMessage {
		t.Fatal("injection accepted")
	}
}
