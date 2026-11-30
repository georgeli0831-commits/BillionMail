// Okwhip modification, 2026-11-30: one session issuer for every login method.
package rbac

import (
	"billionmail-core/internal/model"
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"golang.org/x/crypto/bcrypt"
)

// ErrLoginAccount is deliberately generic so callers never reveal which
// identifier exists.
var ErrLoginAccount = errors.New("invalid login account")

// findLoginAccount keeps the original exact-username lookup first. Only when
// no username matches and the identifier looks like an email does it try a
// case-insensitive email match, and only a single matching account is accepted.
func findLoginAccount(ctx context.Context, identifier string) (*model.Account, error) {
	var account model.Account
	if err := g.DB().Model("account").Ctx(ctx).Where("username", identifier).Scan(&account); err == nil && account.AccountId != 0 {
		return &account, nil
	}
	email := strings.ToLower(strings.TrimSpace(identifier))
	if !strings.Contains(email, "@") || len(email) > 254 {
		return nil, ErrLoginAccount
	}
	var accounts []model.Account
	if err := g.DB().Model("account").Ctx(ctx).Where("LOWER(email) = ?", email).Limit(2).Scan(&accounts); err != nil {
		return nil, ErrLoginAccount
	}
	if len(accounts) != 1 || accounts[0].AccountId == 0 {
		return nil, ErrLoginAccount
	}
	return &accounts[0], nil
}

// Session is the shared response body of every successful login method.
type Session struct {
	Token        string
	RefreshToken string
	TTL          int64
	Account      model.Account
}

// IssueSession creates the same access/refresh token pair and role claims
// that the original password login issues. requireActive is set by
// third-party entry points, which must never sign in a disabled account.
func IssueSession(ctx context.Context, account *model.Account, requireActive bool) (Session, error) {
	if account == nil || account.AccountId == 0 {
		return Session{}, ErrLoginAccount
	}
	if requireActive && account.Status != 1 {
		return Session{}, ErrLoginAccount
	}
	roles, err := Account().GetAccountRoles(ctx, account.AccountId)
	if err != nil {
		return Session{}, err
	}
	roleNames := make([]string, 0, len(roles))
	for _, role := range roles {
		roleNames = append(roleNames, role.RoleName)
	}
	token, _, err := JWT().GenerateToken(account.AccountId, account.Username, roleNames)
	if err != nil {
		return Session{}, err
	}
	refresh, err := JWT().GenerateRefreshToken(account.AccountId, account.Username)
	if err != nil {
		return Session{}, err
	}
	return Session{Token: token, RefreshToken: refresh, TTL: int64(JWT().AccessExpiry.Seconds()), Account: *account}, nil
}

// VerifyAccountPassword re-checks the current password of an active account,
// used before changes to persistent sign-in identities.
func VerifyAccountPassword(ctx context.Context, accountID int64, password string) error {
	if accountID <= 0 || password == "" || len(password) > 256 {
		return ErrLoginAccount
	}
	var account model.Account
	if err := g.DB().Model("account").Ctx(ctx).Where("account_id", accountID).Scan(&account); err != nil || account.AccountId == 0 || account.Status != 1 {
		return ErrLoginAccount
	}
	if bcrypt.CompareHashAndPassword([]byte(account.Password), []byte(password)) != nil {
		return ErrLoginAccount
	}
	return nil
}

// ErrLoginEmail is a generic rejection so the response never reveals which
// other account owns an address.
var ErrLoginEmail = errors.New("该邮箱不能用作登录邮箱（格式无效，或已被其他账号使用）")

var loginEmailPattern = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// NormalizeLoginEmail lower-cases and trims; it returns "" when invalid.
func NormalizeLoginEmail(value string) string {
	email := strings.ToLower(strings.TrimSpace(value))
	if len(email) > 254 || !loginEmailPattern.MatchString(email) {
		return ""
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return ""
	}
	return email
}

// SetLoginEmail changes only the given account's email. Under a transaction
// advisory lock it refuses an address that any other account uses as email
// (case-insensitively) or as username, so email login stays unambiguous and
// can never resolve to another account. Username login is unchanged.
func SetLoginEmail(ctx context.Context, accountID int64, value string) (string, error) {
	email := NormalizeLoginEmail(value)
	if accountID <= 0 || email == "" {
		return "", ErrLoginEmail
	}
	err := g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('okwhip_login_email'))"); err != nil {
			return err
		}
		taken, err := tx.GetValue("SELECT COUNT(*) FROM account WHERE account_id<>? AND (LOWER(email)=? OR LOWER(username)=?)", accountID, email, email)
		if err != nil {
			return err
		}
		if taken.Int() > 0 {
			return ErrLoginEmail
		}
		result, err := tx.Exec("UPDATE account SET email=?, update_time=? WHERE account_id=? AND status=1", email, time.Now().Unix(), accountID)
		if err != nil {
			return err
		}
		if rows, _ := result.RowsAffected(); rows != 1 {
			return ErrLoginAccount
		}
		return nil
	})
	if errors.Is(err, ErrLoginEmail) {
		return "", ErrLoginEmail
	}
	if err != nil {
		return "", ErrLoginAccount
	}
	return email, nil
}
