package sso

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// AccessHeader is added by Cloudflare at the edge. Its signature, issuer,
// audience and expiry are always verified; the header alone proves nothing.
const AccessHeader = "Cf-Access-Jwt-Assertion"

func verifyAccess(ctx context.Context, assertion string) (AccessConfig, *Claims, error) {
	cfg, err := LoadAccess()
	if err != nil {
		return cfg, nil, err
	}
	claims, err := verifyRS256(ctx, assertion, cfg.JWKS(), cfg.AUD, []string{cfg.Issuer()})
	if err != nil {
		return cfg, nil, err
	}
	// Service-token assertions have no user identity and never sign in.
	if claims.Type != "" && claims.Type != "app" {
		return cfg, nil, ErrInvalid
	}
	if claims.Email == "" {
		return cfg, nil, ErrInvalid
	}
	return cfg, claims, nil
}

// AccessLogin returns the account explicitly bound to the Access subject.
func AccessLogin(ctx context.Context, db gdb.DB, assertion string) (int64, error) {
	cfg, claims, err := verifyAccess(ctx, assertion)
	if err != nil {
		return 0, err
	}
	return lookup(ctx, db, ProviderAccess, cfg.Issuer(), claims.Subject)
}

// AccessBind binds the current Access subject to the signed-in account.
func AccessBind(ctx context.Context, db gdb.DB, accountID int64, assertion string) error {
	cfg, claims, err := verifyAccess(ctx, assertion)
	if err != nil {
		return err
	}
	return bind(ctx, db, accountID, ProviderAccess, cfg.Issuer(), claims.Subject, claims.Email)
}

const accessBindPrefix = "OKWHIP_SSO_ACCESS_BIND:"

// AccessLoginTicket serves the top-level navigation to the Access-protected
// /api/okwhip/auth/cf/login path. It returns a single-use ticket bound to a
// fresh browser cookie value that the caller must set on the same response.
func AccessLoginTicket(ctx context.Context, db gdb.DB, assertion string) (ticket, browser string, err error) {
	accountID, err := AccessLogin(ctx, db, assertion)
	if err != nil {
		return "", "", err
	}
	if browser, err = randomToken(); err != nil {
		return "", "", err
	}
	ticket, err = issueTicket(ctx, accountID, digest(browser), ProviderAccess)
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
// binds the verified Access subject to the account that prepared it.
func FinishAccessBind(ctx context.Context, db gdb.DB, nonce, browser, assertion string) (int64, error) {
	if nonce == "" || len(nonce) > 128 {
		return 0, ErrInvalid
	}
	var record accessBindRecord
	if err := takeJSON(ctx, accessBindPrefix+digest(nonce), &record); err != nil {
		return 0, ErrInvalid
	}
	if !sameDigest(browser, record.Browser) {
		return 0, ErrInvalid
	}
	return record.AccountID, AccessBind(ctx, db, record.AccountID, assertion)
}
