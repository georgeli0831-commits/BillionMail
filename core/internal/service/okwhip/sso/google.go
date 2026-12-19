package sso

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const (
	IntentLogin = "login"
	IntentBind  = "bind"
	stateTTL    = 10 * time.Minute
	ticketTTL   = 60 * time.Second
	statePrefix = "OKWHIP_SSO_STATE:"
	ticketPref  = "OKWHIP_SSO_TICKET:"
)

type stateRecord struct {
	Browser   string `json:"b"`
	Nonce     string `json:"n"`
	Verifier  string `json:"v"`
	Intent    string `json:"i"`
	AccountID int64  `json:"a"`
}

// Start is the result of beginning a Google flow. BrowserBinding must be set
// as an HttpOnly cookie on the same response; it never appears in a URL.
type Start struct {
	AuthURL        string
	BrowserBinding string
}

// StartGoogle prepares one authorization request with fresh state, nonce and
// an S256 PKCE verifier. A bind intent requires the signed-in account ID.
func StartGoogle(ctx context.Context, intent string, accountID int64) (Start, error) {
	cfg, err := LoadGoogle()
	if err != nil {
		return Start{}, err
	}
	if (intent != IntentLogin && intent != IntentBind) || (intent == IntentBind) != (accountID > 0) {
		return Start{}, ErrInvalid
	}
	var values [4]string
	for i := range values {
		if values[i], err = randomToken(); err != nil {
			return Start{}, err
		}
	}
	browser, state, nonce, verifier := values[0], values[1], values[2], values[3]
	record := stateRecord{Browser: digest(browser), Nonce: nonce, Verifier: verifier, Intent: intent, AccountID: accountID}
	if err = putJSON(ctx, statePrefix+digest(state), record, stateTTL); err != nil {
		return Start{}, err
	}
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {cfg.RedirectURL()},
		"response_type":         {"code"},
		"scope":                 {"openid email"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	return Start{AuthURL: googleEndpoints.Auth + "?" + query.Encode(), BrowserBinding: browser}, nil
}

// Callback is what the HTTP layer needs after Google redirects back.
type Callback struct {
	Intent    string
	AccountID int64 // bound account for login, binding account for bind
	Ticket    string
}

// FinishGoogle consumes the state once, checks the browser binding, exchanges
// the code with the PKCE verifier and verifies the ID token. A login intent
// returns a single-use login ticket; a bind intent returns a single-use bind
// ticket that CommitBind must redeem with the same account's live session.
// Both are bound to the same browser.
func FinishGoogle(ctx context.Context, db gdb.DB, state, code, browser string) (Callback, error) {
	cfg, err := LoadGoogle()
	if err != nil {
		return Callback{}, err
	}
	if state == "" || len(state) > 128 || code == "" || len(code) > 2048 {
		return Callback{}, ErrInvalid
	}
	var record stateRecord
	if err = takeJSON(ctx, statePrefix+digest(state), &record); err != nil {
		return Callback{}, ErrInvalid
	}
	if !sameDigest(browser, record.Browser) {
		return Callback{}, ErrInvalid
	}
	raw, err := exchangeCode(ctx, cfg, code, record.Verifier)
	if err != nil {
		return Callback{}, err
	}
	claims, err := verifyRS256(ctx, raw, googleEndpoints.JWKS, cfg.ClientID, googleEndpoints.Issuers)
	if err != nil || record.Nonce == "" || !sameNonce(claims.Nonce, record.Nonce) {
		return Callback{}, ErrInvalid
	}
	// The optional allow list narrows both binding and sign-in.
	policy, err := checkIdentity(ProviderGoogle, claims.Email, emailVerified(claims.EmailVerified))
	if err != nil {
		return Callback{}, err
	}
	// Google may use either issuer spelling; store one canonical value.
	issuer := googleEndpoints.Issuers[0]
	switch record.Intent {
	case IntentBind:
		// Nothing is written yet: the page commits with the current session.
		ticket, err := issueBindTicket(ctx, bindTicketRecord{
			AccountID: record.AccountID, Browser: record.Browser, Provider: ProviderGoogle,
			Issuer: issuer, Subject: claims.Subject, Email: claims.Email, Policy: policy,
		})
		if err != nil {
			return Callback{}, err
		}
		return Callback{Intent: IntentBind, AccountID: record.AccountID, Ticket: ticket}, nil
	case IntentLogin:
		accountID, err := lookup(ctx, db, ProviderGoogle, issuer, claims.Subject)
		if err != nil {
			return Callback{}, err
		}
		ticket, err := issueTicket(ctx, accountID, record.Browser, ProviderGoogle, policy)
		if err != nil {
			return Callback{}, err
		}
		return Callback{Intent: IntentLogin, AccountID: accountID, Ticket: ticket}, nil
	}
	return Callback{}, ErrInvalid
}

func sameNonce(a, b string) bool { return a != "" && sameDigest(a, digest(b)) }

func exchangeCode(ctx context.Context, cfg GoogleConfig, code, verifier string) (string, error) {
	client, err := newHTTPClient()
	if err != nil {
		return "", errors.New("登录服务连接不可用")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"redirect_uri":  {cfg.RedirectURL()},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleEndpoints.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", ErrInvalid
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("登录服务连接失败")
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10+1))
	if res.StatusCode != http.StatusOK || media != "application/json" || err != nil || len(raw) > 64<<10 {
		return "", ErrInvalid
	}
	var body struct {
		IDToken string `json:"id_token"`
	}
	if json.Unmarshal(raw, &body) != nil || body.IDToken == "" {
		return "", ErrInvalid
	}
	// The access token is discarded: the console never calls Google APIs.
	return body.IDToken, nil
}

type ticketRecord struct {
	AccountID int64  `json:"a"`
	Browser   string `json:"b"`
	Provider  string `json:"p"`
	Policy    string `json:"policy"`
}

func issueTicket(ctx context.Context, accountID int64, browserDigest, provider, policy string) (string, error) {
	ticket, err := randomToken()
	if err != nil {
		return "", err
	}
	return ticket, putJSON(ctx, ticketPref+digest(ticket), ticketRecord{accountID, browserDigest, provider, policy}, ticketTTL)
}

// RedeemTicket returns the account for a single-use ticket presented by the
// same browser that started the flow.
func RedeemTicket(ctx context.Context, ticket, browser string) (int64, string, error) {
	if ticket == "" || len(ticket) > 128 {
		return 0, "", ErrInvalid
	}
	var record ticketRecord
	if err := takeJSON(ctx, ticketPref+digest(ticket), &record); err != nil {
		return 0, "", ErrInvalid
	}
	if !sameDigest(browser, record.Browser) || record.AccountID <= 0 || !policyCurrent(record.Policy) {
		return 0, "", ErrInvalid
	}
	return record.AccountID, record.Provider, nil
}

const bindTicketPrefix = "OKWHIP_SSO_BIND_TICKET:"

type bindTicketRecord struct {
	AccountID int64  `json:"a"`
	Browser   string `json:"b"`
	Provider  string `json:"p"`
	Issuer    string `json:"i"`
	Subject   string `json:"s"`
	Email     string `json:"e"`
	Policy    string `json:"policy"`
}

func issueBindTicket(ctx context.Context, record bindTicketRecord) (string, error) {
	ticket, err := randomToken()
	if err != nil {
		return "", err
	}
	return ticket, putJSON(ctx, bindTicketPrefix+digest(ticket), record, stateTTL)
}

// ErrBindSession is returned when the session committing a bind is not the
// account that started it, or that account is no longer an active admin.
var ErrBindSession = errors.New("绑定须由发起绑定的同一管理员账号在同一浏览器完成")

// CommitBind redeems a bind ticket once. The caller passes the account of the
// current JWT session and a live check that the account is still an active
// administrator; the ticket must have been issued to that account and browser.
func CommitBind(ctx context.Context, db gdb.DB, ticket, browser string, sessionAccountID int64, activeAdmin func(int64) bool) (string, error) {
	if ticket == "" || len(ticket) > 128 || sessionAccountID <= 0 {
		return "", ErrInvalid
	}
	var record bindTicketRecord
	if err := takeJSON(ctx, bindTicketPrefix+digest(ticket), &record); err != nil {
		return "", ErrInvalid
	}
	if !sameDigest(browser, record.Browser) || record.AccountID != sessionAccountID {
		return "", ErrBindSession
	}
	if activeAdmin == nil || !activeAdmin(record.AccountID) {
		return "", ErrBindSession
	}
	if !policyCurrent(record.Policy) {
		return "", ErrNotAllowed
	}
	if err := bind(ctx, db, record.AccountID, record.Provider, record.Issuer, record.Subject, record.Email); err != nil {
		return "", err
	}
	return record.Provider, nil
}
