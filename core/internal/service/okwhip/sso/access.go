package sso

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// AccessHeader is added by Cloudflare at the edge. Its signature, issuer,
// audience and expiry are always verified; the header alone proves nothing.
const AccessHeader = "Cf-Access-Jwt-Assertion"

type accessIdentity struct {
	issuer, subject, email, policy string
}

func verifyAccess(ctx context.Context, assertion string) (accessIdentity, error) {
	cfg, err := LoadAccess()
	if err != nil {
		return accessIdentity{}, err
	}
	claims, err := verifyRS256(ctx, assertion, cfg.JWKS(), cfg.AUD, []string{cfg.Issuer()})
	if err != nil {
		return accessIdentity{}, err
	}
	// Service-token assertions have no user identity and never sign in.
	if (claims.Type != "" && claims.Type != "app") || claims.Email == "" {
		return accessIdentity{}, ErrInvalid
	}
	// Access only issues assertions for identities its IdP authenticated.
	policy, err := checkIdentity(ProviderAccess, claims.Email, true)
	if err != nil {
		return accessIdentity{}, err
	}
	return accessIdentity{cfg.Issuer(), claims.Subject, claims.Email, policy}, nil
}

// AccessLogin returns the account explicitly bound to the Access subject.
func AccessLogin(ctx context.Context, db gdb.DB, assertion string) (int64, error) {
	id, _, err := accessAccount(ctx, db, assertion)
	return id, err
}

func accessAccount(ctx context.Context, db gdb.DB, assertion string) (int64, string, error) {
	identity, err := verifyAccess(ctx, assertion)
	if err != nil {
		return 0, "", err
	}
	id, err := lookup(ctx, db, ProviderAccess, identity.issuer, identity.subject)
	return id, identity.policy, err
}

const accessBindPrefix = "OKWHIP_SSO_ACCESS_BIND:"

// AccessLoginTicket serves the top-level navigation to the Access-protected
// /api/okwhip/auth/cf/login path. It returns a single-use ticket bound to a
// fresh browser cookie value that the caller must set on the same response.
func AccessLoginTicket(ctx context.Context, db gdb.DB, assertion string) (ticket, browser string, err error) {
	accountID, policy, err := accessAccount(ctx, db, assertion)
	if err != nil {
		return "", "", err
	}
	if browser, err = randomToken(); err != nil {
		return "", "", err
	}
	ticket, err = issueTicket(ctx, accountID, digest(browser), ProviderAccess, policy)
	return ticket, browser, err
}

type accessBindRecord struct {
	AccountID int64  `json:"a"`
	Browser   string `json:"b"`
}

// PrepareAccessBind is called by a signed-in administrator over the normal
// JWT-protected API. The returned nonce goes in the top-level navigation URL;
// the browser value goes in an HttpOnly cookie.
func PrepareAccessBind(ctx context.Context, accountID int64) (nonce, browser string, err error) {
	if _, err = LoadAccess(); err != nil {
		return "", "", err
	}
	if accountID <= 0 {
		return "", "", ErrInvalid
	}
	if nonce, err = randomToken(); err != nil {
		return "", "", err
	}
	if browser, err = randomToken(); err != nil {
		return "", "", err
	}
	return nonce, browser, putJSON(ctx, accessBindPrefix+digest(nonce), accessBindRecord{accountID, digest(browser)}, stateTTL)
}

// FinishAccessBind consumes the nonce once, checks the browser cookie and
// verifies the Access assertion. It returns a single-use bind ticket that
// CommitBind redeems with the same account's live session; nothing is written
// here.
func FinishAccessBind(ctx context.Context, nonce, browser, assertion string) (string, error) {
	if nonce == "" || len(nonce) > 128 {
		return "", ErrInvalid
	}
	var record accessBindRecord
	if err := takeJSON(ctx, accessBindPrefix+digest(nonce), &record); err != nil {
		return "", ErrInvalid
	}
	if !sameDigest(browser, record.Browser) {
		return "", ErrInvalid
	}
	identity, err := verifyAccess(ctx, assertion)
	if err != nil {
		return "", err
	}
	return issueBindTicket(ctx, bindTicketRecord{
		AccountID: record.AccountID, Browser: record.Browser, Provider: ProviderAccess,
		Issuer: identity.issuer, Subject: identity.subject, Email: identity.email, Policy: identity.policy,
	})
}
