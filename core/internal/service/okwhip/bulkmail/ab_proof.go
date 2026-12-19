package bulkmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/net/publicsuffix"
)

type abAuthResults struct {
	SPF   string
	DMARC string
}

var (
	abAuthResult   = regexp.MustCompile(`^([a-z]+)=([a-z]+)(?:\s|$)`)
	abAuthProperty = regexp.MustCompile(`(?:^|\s)(header\.[a-z]+)\s*=\s*(?:"([^"]+)"|([^\s;]+))`)
)

func abCheckedHeaders(raw string, canary ABReceipt, sender, expectedLink string) (abAuthResults, error) {
	var out abAuthResults
	if len(raw) == 0 || len(raw) > 64<<10 || expectedLink == "" {
		return out, ErrABProof
	}
	message, err := mail.ReadMessage(strings.NewReader(strings.TrimRight(raw, "\r\n") + "\r\n\r\n"))
	if err != nil {
		return out, ErrABProof
	}
	// Only original headers are needed. The caller should omit the message body.
	if rest, err := io.ReadAll(message.Body); err != nil || strings.TrimSpace(string(rest)) != "" {
		return out, ErrABProof
	}
	h := message.Header
	if len(h["Delivered-To"]) != 1 || len(h["To"]) != 1 || len(h["From"]) != 1 ||
		!abAddressMatches(h.Get("Delivered-To"), canary.Email) || !abAddressMatches(h.Get("To"), canary.Email) ||
		!abAddressMatches(h.Get("From"), sender) {
		return out, ErrABProof
	}
	if len(h["List-Unsubscribe"]) != 1 || len(h["List-Unsubscribe-Post"]) != 1 ||
		strings.TrimSpace(h.Get("List-Unsubscribe")) != expectedLink ||
		!strings.EqualFold(strings.TrimSpace(h.Get("List-Unsubscribe-Post")), "List-Unsubscribe=One-Click") {
		return out, ErrABProof
	}
	var gmail string
	for _, name := range h["Authentication-Results"] {
		if service, _, _ := strings.Cut(name, ";"); strings.EqualFold(strings.TrimSpace(service), "mx.google.com") {
			if gmail != "" {
				return out, ErrABProof
			}
			gmail = name
		}
	}
	if gmail == "" {
		return out, ErrABProof
	}
	domain := sender[strings.LastIndexByte(sender, '@')+1:]
	hasSignedPass := false
	for _, section := range strings.Split(gmail, ";")[1:] {
		section = strings.TrimSpace(section)
		match := abAuthResult.FindStringSubmatch(section)
		if len(match) == 0 {
			continue
		}
		switch match[1] {
		case "spf":
			if out.SPF != "" {
				return abAuthResults{}, ErrABProof
			}
			out.SPF = match[2]
		case "dmarc":
			if out.DMARC != "" {
				return abAuthResults{}, ErrABProof
			}
			out.DMARC = match[2]
		case "dkim":
			if match[2] == "pass" && abDKIMCoverage(h["Dkim-Signature"], section, domain) {
				hasSignedPass = true
			}
		}
	}
	if !hasSignedPass || out.SPF != "pass" || out.DMARC != "pass" {
		return abAuthResults{}, ErrABProof
	}
	return out, nil
}

func abAddressMatches(raw, want string) bool {
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return false
	}
	actual, err := suppression.Normalize("email", address.Address)
	expected, expectedErr := suppression.Normalize("email", want)
	return err == nil && expectedErr == nil && actual == expected
}

// The original provider request is the binding between this receipt and its
// message. The provider is free to synthesize a different transport Message-ID.
func abCanaryEvidence(ctx context.Context, tx gdb.TX, taskID int64, canary ABReceipt) (sender, link string, err error) {
	row, err := tx.Ctx(ctx).GetOne(`SELECT q.recipient_id,t.frozen->'sender'->>'email' AS sender,
 CAST(t.frozen->>'group_id' AS BIGINT) AS group_id,d.payload
 FROM okwhip_bulk_ab_recipients q JOIN okwhip_bulk_ab_tasks t ON t.task_id=q.task_id
 JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||q.task_id::text||':'||q.recipient_id::text
 WHERE q.task_id=? AND q.variant='A' AND q.position=1 AND q.email_norm=? AND d.state='accepted' AND d.provider_id=?`,
		taskID, canary.Email, canary.ProviderID)
	if err != nil {
		return "", "", err
	}
	var request struct {
		Headers map[string]string `json:"headers"`
	}
	if row.IsEmpty() || json.Unmarshal(row["payload"].Bytes(), &request) != nil {
		return "", "", ErrABProof
	}
	link = request.Headers["List-Unsubscribe"]
	token, err := abTrustedOneClick(link)
	if err != nil || request.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		return "", "", ErrABProof
	}
	issued, err := tx.Ctx(ctx).GetOne(`SELECT id FROM okwhip_unsubscribe_tokens
 WHERE token_hash=? AND purpose='unsubscribe' AND task_id=? AND item_id=? AND group_id=? AND recipient=? AND expires_at>?`,
		abHash([]byte(token)), taskID, row["recipient_id"].Int64(), row["group_id"].Int64(), canary.Email, abNow().Unix())
	if err != nil {
		return "", "", err
	}
	if issued.IsEmpty() {
		return "", "", ErrABProof
	}
	return row["sender"].String(), link, nil
}

func abTrustedOneClick(value string) (string, error) {
	if !strings.HasPrefix(value, "<") || !strings.HasSuffix(value, ">") {
		return "", ErrABProof
	}
	endpoint, err := url.Parse(value[1 : len(value)-1])
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil ||
		endpoint.EscapedPath() != unsubscribe.PublicPath || endpoint.Fragment != "" ||
		endpoint.Scheme+"://"+endpoint.Host != strings.TrimSuffix(os.Getenv(unsubscribe.PublicOriginEnv), "/") {
		return "", ErrABProof
	}
	token, found := strings.CutPrefix(endpoint.RawQuery, "token=")
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if !found || err != nil || len(token) != 43 || len(decoded) != 32 {
		return "", ErrABProof
	}
	return token, nil
}

func abDKIMCoverage(headers []string, passingResult, fromDomain string) bool {
	properties := make(map[string]string)
	for _, match := range abAuthProperty.FindAllStringSubmatch(passingResult, -1) {
		properties[match[1]] = match[2] + match[3]
	}
	signer := properties["header.d"]
	if signer == "" {
		identity := properties["header.i"]
		separator := strings.LastIndexByte(identity, '@')
		if separator >= 0 {
			signer = identity[separator+1:]
		}
	}
	selector, signaturePrefix := properties["header.s"], properties["header.b"]
	if signer == "" || selector == "" || len(signaturePrefix) < 6 || !abDomainAligned(signer, fromDomain) {
		return false
	}
	matches := 0
	signedBoth := false
	for _, header := range headers {
		fields := make(map[string]string)
		for _, part := range strings.Split(header, ";") {
			if key, value, ok := strings.Cut(part, "="); ok {
				fields[strings.TrimSpace(key)] = strings.Join(strings.Fields(value), "")
			}
		}
		if !strings.EqualFold(fields["d"], signer) || !strings.EqualFold(fields["s"], selector) ||
			!strings.HasPrefix(fields["b"], signaturePrefix) {
			continue
		}
		matches++
		named := strings.Split(strings.ToLower(fields["h"]), ":")
		signedBoth = slices.Contains(named, "list-unsubscribe") && slices.Contains(named, "list-unsubscribe-post")
	}
	return matches == 1 && signedBoth
}

func abDomainAligned(signer, from string) bool {
	signer, from = strings.ToLower(signer), strings.ToLower(from)
	if signer == from {
		return true
	}
	root, err := publicsuffix.EffectiveTLDPlusOne(signer)
	fromRoot, fromErr := publicsuffix.EffectiveTLDPlusOne(from)
	return err == nil && fromErr == nil && root == fromRoot
}

func ConfirmABProof(ctx context.Context, db gdb.DB, actor int64, in ABProof) (ABRun, error) {
	if db == nil || actor <= 0 || in.RunID <= 0 || !in.Confirmed ||
		!validCampaignText(in.ProviderID, 1, 200) || !validCampaignText(in.ProofReference, 5, 240) {
		return ABRun{}, ErrABProof
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := lockAB(ctx, tx, false); err != nil {
			return err
		}
		row, err := abLoadRun(ctx, tx, actor, in.RunID)
		if err != nil {
			return err
		}
		if _, err := abValidateRun(ctx, tx, row, "A"); err != nil {
			return err
		}
		receipts, taskID, err := abReceipts(ctx, tx, in.RunID, "A")
		if err != nil {
			return err
		}
		if taskID <= 0 || len(receipts) != abCount || receipts[0].State != "accepted" ||
			receipts[0].ProviderID != in.ProviderID || receipts[0].AcceptedAt <= 0 {
			return ErrABProof
		}
		digest := abHash([]byte(in.Headers))
		if row["canary_verified_at"].Int64() > 0 {
			if row["proof_hash"].String() != digest || row["proof_reference"].String() != in.ProofReference {
				return ErrABProof
			}
			return nil
		}
		sender, link, err := abCanaryEvidence(ctx, tx, taskID, receipts[0])
		if err != nil {
			return err
		}
		auth, err := abCheckedHeaders(in.Headers, receipts[0], sender, link)
		if err != nil {
			return err
		}
		_, err = tx.Ctx(ctx).Exec(`UPDATE okwhip_bulk_ab_runs SET canary_verified_at=?,canary_provider_id=?,
 proof_reference=?,proof_hash=?,canary_spf=?,canary_dmarc=? WHERE id=?`,
			abNow().Unix(), in.ProviderID, in.ProofReference, digest, auth.SPF, auth.DMARC, in.RunID)
		return err
	})
	if err != nil {
		return ABRun{}, err
	}
	return GetAB(ctx, db, actor, in.RunID)
}

type ABCloseInput struct {
	RunID     int64 `json:"run_id"`
	Confirmed bool  `json:"confirmed"`
}

func ConfirmABClose(ctx context.Context, db gdb.DB, actor int64, in ABCloseInput) (ABRun, error) {
	if !in.Confirmed || in.RunID <= 0 {
		return ABRun{}, ErrABRun
	}
	if err := CloseAB(ctx, db, actor, in.RunID); err != nil {
		return ABRun{}, err
	}
	return GetAB(ctx, db, actor, in.RunID)
}

var ErrABUnsettled = fmt.Errorf("%w: resolve uncertain dispatch receipts before closing", ErrABHeld)

func CloseAB(ctx context.Context, db gdb.DB, actor, id int64) error {
	if db == nil || actor <= 0 || id <= 0 {
		return ErrABRun
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := lockAB(ctx, tx, false); err != nil {
			return err
		}
		row, err := abLoadRun(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if row["closed_at"].Int64() > 0 {
			return nil
		}
		for _, variant := range [2]string{"A", "B"} {
			receipts, _, err := abReceipts(ctx, tx, id, variant)
			if err != nil {
				return err
			}
			for _, receipt := range receipts {
				if receipt.State == "sending" || receipt.State == "unknown" {
					return ErrABUnsettled
				}
			}
		}
		if _, err := tx.Ctx(ctx).Exec("UPDATE okwhip_bulk_ab_runs SET closed_at=?,closed_by=? WHERE id=? AND owner_id=?", abNow().Unix(), actor, id, actor); err != nil {
			return err
		}
		_, err = tx.Ctx(ctx).Exec("UPDATE email_tasks SET active=0 WHERE id IN (SELECT task_id FROM okwhip_bulk_ab_tasks WHERE run_id=?)", id)
		return err
	})
}
