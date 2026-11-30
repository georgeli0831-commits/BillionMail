package sso

import (
	"context"
	"errors"
	"strings"

	"github.com/gogf/gf/v2/database/gdb"
)

func SchemaStatements() []string {
	return []string{`CREATE TABLE IF NOT EXISTS okwhip_auth_identities (
 id BIGSERIAL PRIMARY KEY,
 account_id BIGINT NOT NULL REFERENCES account(account_id) ON DELETE CASCADE,
 provider VARCHAR(32) NOT NULL CHECK (provider IN ('google','cloudflare_access')),
 issuer VARCHAR(255) NOT NULL, subject VARCHAR(255) NOT NULL,
 email VARCHAR(254) NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL, last_login_at BIGINT NOT NULL DEFAULT 0,
 UNIQUE(provider, issuer, subject), UNIQUE(account_id, provider))`}
}

// Identity is what the owner sees; it never includes tokens.
type Identity struct {
	Provider    string `json:"provider"`
	Email       string `json:"email"`
	CreatedAt   int64  `json:"created_at"`
	LastLoginAt int64  `json:"last_login_at"`
}

var ErrAlreadyBound = errors.New("该第三方身份已绑定其他账号，或本账号已绑定同类身份，请先解绑")

func bind(ctx context.Context, db gdb.DB, accountID int64, provider, issuer, subject, email string) error {
	if accountID <= 0 || subject == "" {
		return ErrInvalid
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 {
		email = ""
	}
	result, err := db.Exec(ctx, `INSERT INTO okwhip_auth_identities(account_id,provider,issuer,subject,email,created_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`, accountID, provider, issuer, subject, email, now().Unix())
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return ErrAlreadyBound
	}
	return nil
}

// lookup returns the bound account. Email is never used for matching.
func lookup(ctx context.Context, db gdb.DB, provider, issuer, subject string) (int64, error) {
	row, err := db.GetOne(ctx, `SELECT account_id FROM okwhip_auth_identities WHERE provider=? AND issuer=? AND subject=?`, provider, issuer, subject)
	if err != nil {
		return 0, err
	}
	if row.IsEmpty() {
		return 0, ErrNotBound
	}
	_, _ = db.Exec(ctx, `UPDATE okwhip_auth_identities SET last_login_at=? WHERE provider=? AND issuer=? AND subject=?`, now().Unix(), provider, issuer, subject)
	return row["account_id"].Int64(), nil
}

func List(ctx context.Context, db gdb.DB, accountID int64) ([]Identity, error) {
	rows, err := db.GetAll(ctx, `SELECT provider,email,created_at,last_login_at FROM okwhip_auth_identities WHERE account_id=? ORDER BY provider`, accountID)
	if err != nil {
		return nil, err
	}
	result := make([]Identity, 0, len(rows))
	for _, row := range rows {
		result = append(result, Identity{row["provider"].String(), row["email"].String(), row["created_at"].Int64(), row["last_login_at"].Int64()})
	}
	return result, nil
}

func Unbind(ctx context.Context, db gdb.DB, accountID int64, provider string) error {
	if provider != ProviderGoogle && provider != ProviderAccess {
		return ErrInvalid
	}
	_, err := db.Exec(ctx, `DELETE FROM okwhip_auth_identities WHERE account_id=? AND provider=?`, accountID, provider)
	return err
}
