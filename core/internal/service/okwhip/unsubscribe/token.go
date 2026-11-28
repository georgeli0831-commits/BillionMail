package unsubscribe

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const tokenLifetime = 365 * 24 * time.Hour

func validateReference(ref Reference, issuance bool) error {
	if _, err := suppression.Normalize("email", ref.Recipient); err != nil {
		return &ValidationError{"invalid unsubscribe recipient"}
	}
	if ref.GroupID < 0 || ref.APITemplateID < 0 || ref.TaskID < 0 || ref.LogID < 0 || ref.ItemID < 0 {
		return &ValidationError{"invalid unsubscribe reference"}
	}
	if issuance && (ref.GroupID == 0 || (ref.APITemplateID == 0) == (ref.TaskID == 0)) {
		return &ValidationError{"unsubscribe issuance requires one API template or task and an exact group"}
	}
	if len(ref.Provenance) == 0 || len(ref.Provenance) > 64 || strings.TrimSpace(ref.Provenance) != ref.Provenance {
		return &ValidationError{"invalid unsubscribe provenance"}
	}
	return nil
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func tokenHash(token string) (string, error) {
	if len(token) != 43 {
		return "", ErrUnknownToken
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return "", ErrUnknownToken
	}
	return hash(token), nil
}

func (s *Store) Issue(ctx context.Context, ref Reference) (Link, error) {
	if !Enabled() {
		return Link{}, ErrDisabled
	}
	if err := ValidateConfig(); err != nil {
		return Link{}, &ValidationError{"invalid U2 issuance configuration"}
	}
	if err := validateReference(ref, true); err != nil {
		return Link{}, err
	}
	if s == nil || s.DB == nil {
		return Link{}, &UnavailableError{errors.New("missing unsubscribe database")}
	}
	random := s.random
	if random == nil {
		random = rand.Read
	}
	bytes := make([]byte, 32)
	if n, err := random(bytes); err != nil || n != len(bytes) {
		return Link{}, &UnavailableError{errors.New("unsubscribe entropy unavailable")}
	}
	token := base64.RawURLEncoding.EncodeToString(bytes)
	now := s.currentTime()
	expires := now.Add(tokenLifetime)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.DB.Exec(ctx, `INSERT INTO okwhip_unsubscribe_tokens
 (token_hash,purpose,recipient,group_id,api_template_id,task_id,log_id,item_id,provenance,issued_at,expires_at,created_at,updated_at)
 VALUES (?,'unsubscribe',?,?,?,?,?,?,?,?,?,?,?)`, hash(token), ref.Recipient, ref.GroupID, ref.APITemplateID,
		ref.TaskID, ref.LogID, ref.ItemID, ref.Provenance, now.Unix(), expires.Unix(), now.Unix(), now.Unix())
	if err != nil {
		return Link{}, &UnavailableError{err}
	}
	origin, _ := trustedOrigin()
	return Link{Token: token, URL: origin + PublicPath + "?token=" + token, ExpiresAt: expires}, nil
}

func referenceFromRow(row gdb.Record) Reference {
	return Reference{Recipient: row["recipient"].String(), GroupID: row["group_id"].Int64(),
		APITemplateID: row["api_template_id"].Int64(), TaskID: row["task_id"].Int64(),
		LogID: row["log_id"].Int64(), ItemID: row["item_id"].Int64(), Provenance: row["provenance"].String()}
}

func (s *Store) Lookup(ctx context.Context, token string) (Reference, error) {
	key, err := tokenHash(token)
	if err != nil {
		return Reference{}, err
	}
	if s == nil || s.DB == nil {
		return Reference{}, &UnavailableError{errors.New("missing unsubscribe database")}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	row, err := s.DB.GetOne(ctx, `SELECT * FROM okwhip_unsubscribe_tokens WHERE token_hash=? AND purpose='unsubscribe'`, key)
	if err != nil {
		return Reference{}, &UnavailableError{err}
	}
	if row.IsEmpty() {
		return Reference{}, ErrUnknownToken
	}
	if row["expires_at"].Int64() <= s.currentTime().Unix() {
		return Reference{}, ErrExpiredToken
	}
	return referenceFromRow(row), nil
}

// HasTokenStorage distinguishes a definitively absent relation from a database
// outage for verified legacy fallback. It is read-only and ignores all flags.
func (s *Store) HasTokenStorage(ctx context.Context) (bool, error) {
	if s == nil || s.DB == nil {
		return false, &UnavailableError{errors.New("missing unsubscribe database")}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	row, err := s.DB.GetOne(ctx, `SELECT to_regclass('okwhip_unsubscribe_tokens') AS storage`)
	if err != nil {
		return false, &UnavailableError{err}
	}
	return row["storage"].String() != "", nil
}
