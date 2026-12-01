package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/database/gdb"
)

var clientPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
var rawPattern = regexp.MustCompile(`^bmcp_[A-Za-z0-9_-]{43}$`)
var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func digest(value []byte) string { hash := sha256.Sum256(value); return hex.EncodeToString(hash[:]) }
func inputDigest(action string, input interface{}) string {
	encoded, _ := json.Marshal(struct {
		Action string
		Input  interface{}
	}{action, input})
	return digest(encoded)
}
func validKey(key string) bool {
	return len(key) >= 8 && len(key) <= 128 && strings.TrimSpace(key) == key
}

func normalizeIssue(input IssueInput) (IssueInput, error) {
	if !input.Confirm || !validKey(input.IdempotencyKey) || !clientPattern.MatchString(input.ClientID) || len(input.Scopes) == 0 || len(input.Scopes) > len(authz.AgentActions()) {
		return input, ErrInvalid
	}
	if input.ValidDays == 0 {
		input.ValidDays = 30
		if authz.IsDraftClient(input.ClientID) {
			input.ValidDays = DraftValidDays
		}
		if authz.IsCustomerAuditClient(input.ClientID) {
			input.ValidDays = CustomerAuditValidDays
		}
		if authz.IsAcquisitionClient(input.ClientID) {
			input.ValidDays = AcquisitionValidDays
		}
		if authz.IsImportClient(input.ClientID) {
			input.ValidDays = ImportValidDays
		}
		if IsRemoteClient(input.ClientID) {
			input.ValidDays = RemoteValidDays
		}
	}
	if input.ValidDays < 1 || input.ValidDays > 90 || (authz.IsDraftClient(input.ClientID) && input.ValidDays != DraftValidDays) || (authz.IsCustomerAuditClient(input.ClientID) && input.ValidDays != CustomerAuditValidDays) || (authz.IsAcquisitionClient(input.ClientID) && input.ValidDays != AcquisitionValidDays) || (authz.IsImportClient(input.ClientID) && input.ValidDays != ImportValidDays) || (IsRemoteClient(input.ClientID) && input.ValidDays != RemoteValidDays) || (ProductionRemote() && !IsSocketClient(input.ClientID)) {
		return input, ErrInvalid
	}
	seen := map[string]bool{}
	for _, scope := range input.Scopes {
		if !authz.IsAgentAction(authz.Action(scope)) || seen[scope] || !validClientScope(input.ClientID, scope) {
			return input, ErrInvalid
		}
		seen[scope] = true
	}
	input.Scopes = append([]string(nil), input.Scopes...)
	sort.Strings(input.Scopes)
	return input, nil
}
func metadata(row gdb.Record) TokenMetadata {
	result := TokenMetadata{ID: row["id"].Int64(), ClientID: row["client_id"].String(), AccountID: row["account_id"].Int64(), CreatedAt: row["created_at"].Int64(), ExpiresAt: row["expires_at"].Int64(), RevokedAt: row["revoked_at"].Int64(), LastUsedAt: row["last_used_at"].Int64()}
	_ = json.Unmarshal(row["scopes"].Bytes(), &result.Scopes)
	return result
}
func (s *Store) ready() error {
	if !Enabled() {
		return ErrDisabled
	}
	if ValidateConfig() != nil || s == nil || s.DB == nil {
		return ErrUnavailable
	}
	return nil
}
func (s *Store) owner(ctx context.Context, p authz.Principal, action authz.Action) error {
	if err := s.ready(); err != nil {
		return err
	}
	if p.Channel != "ui" || authz.Authorize(ctx, s.DB, p, action) != nil {
		return ErrForbidden
	}
	return nil
}

func (s *Store) Issue(ctx context.Context, owner authz.Principal, input IssueInput) (IssuedToken, error) {
	if err := s.owner(ctx, owner, authz.AgentTokenIssue); err != nil {
		return IssuedToken{}, err
	}
	input, err := normalizeIssue(input)
	if err != nil {
		return IssuedToken{}, err
	}
	var result IssuedToken
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(2026112909)`); err != nil {
			return err
		}
		replayed, tokenID, err := ownerReplay(tx, owner.AccountID, input.IdempotencyKey, inputDigest("issue", input))
		if err != nil {
			return err
		}
		if replayed {
			row, err := tx.GetOne(`SELECT * FROM okwhip_agent_tokens WHERE id=?`, tokenID)
			if err != nil {
				return err
			}
			if row.IsEmpty() {
				return ErrUnavailable
			}
			result.TokenMetadata = metadata(row)
			return nil
		}
		existing, err := tx.GetOne(`SELECT id FROM okwhip_agent_tokens WHERE client_id=? AND revoked_at=0`, input.ClientID)
		if err != nil {
			return err
		}
		if !existing.IsEmpty() {
			return ErrConflict
		}
		var nonce [32]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			return err
		}
		raw := "bmcp_" + base64.RawURLEncoding.EncodeToString(nonce[:])
		role, err := tx.GetOne(`SELECT role_id FROM role WHERE role_name='agent' AND status=1`)
		if err != nil {
			return err
		}
		if role.IsEmpty() {
			return ErrUnavailable
		}
		// Invalid bcrypt value deliberately gives this identity no console login.
		account, err := tx.GetOne(`INSERT INTO account(username,password,email,status) VALUES (?,'!mcp-only','',1) RETURNING account_id`, "mcp-"+input.ClientID+"-"+digest([]byte(raw))[:8])
		if err != nil {
			return err
		}
		accountID := account["account_id"].Int64()
		if _, err = tx.Exec(`INSERT INTO account_role(account_id,role_id) VALUES (?,?)`, accountID, role["role_id"].Int64()); err != nil {
			return err
		}
		scopes, _ := json.Marshal(input.Scopes)
		now := time.Now().Unix()
		row, err := tx.GetOne(`INSERT INTO okwhip_agent_tokens(client_id,account_id,verifier,scopes,expires_at,created_at,updated_at) VALUES (?,?,?,CAST(? AS JSONB),?,?,?) RETURNING *`, input.ClientID, accountID, digest([]byte(raw)), string(scopes), now+int64(input.ValidDays)*86400, now, now)
		if err != nil {
			return err
		}
		result = IssuedToken{TokenMetadata: metadata(row), Token: raw, Created: true}
		return ownerAudit(tx, owner.AccountID, input.IdempotencyKey, inputDigest("issue", input), "issue", result.ID)
	})
	if err != nil {
		return IssuedToken{}, safeStorage(err)
	}
	return result, nil
}

func (s *Store) Authenticate(ctx context.Context, raw string) (Identity, error) {
	if err := s.ready(); err != nil {
		return Identity{}, err
	}
	if !rawPattern.MatchString(raw) {
		return Identity{}, ErrUnauthorized
	}
	row, err := s.DB.GetOne(ctx, `SELECT * FROM okwhip_agent_tokens WHERE verifier=? AND revoked_at=0 AND expires_at>?`, digest([]byte(raw)), time.Now().Unix())
	if err != nil {
		return Identity{}, ErrUnavailable
	}
	if row.IsEmpty() {
		return Identity{}, ErrUnauthorized
	}
	meta := metadata(row)
	if meta.ID <= 0 || meta.AccountID <= 0 || !clientPattern.MatchString(meta.ClientID) {
		return Identity{}, ErrUnauthorized
	}
	roles, err := authz.ActiveRoles(ctx, s.DB, meta.AccountID)
	if err != nil || !authz.HasRole(roles, "agent") {
		return Identity{}, ErrUnauthorized
	}
	if len(meta.Scopes) == 0 || len(meta.Scopes) > len(authz.AgentActions()) {
		return Identity{}, ErrUnauthorized
	}
	for _, scope := range meta.Scopes {
		if !authz.IsAgentAction(authz.Action(scope)) {
			return Identity{}, ErrUnauthorized
		}
	}
	if !authz.ValidAgentScopeProfile(meta.ClientID, meta.Scopes) {
		return Identity{}, ErrUnauthorized
	}
	if authz.IsDraftClient(meta.ClientID) && !DraftTokenAllowed(meta.ClientID, meta.Scopes, meta.CreatedAt, meta.ExpiresAt) {
		return Identity{}, ErrUnauthorized
	}
	if authz.IsCustomerAuditClient(meta.ClientID) && !CustomerAuditTokenAllowed(meta.ClientID, meta.Scopes, meta.CreatedAt, meta.ExpiresAt) {
		return Identity{}, ErrUnauthorized
	}
	if authz.IsAcquisitionClient(meta.ClientID) && !AcquisitionTokenAllowed(meta.ClientID, meta.Scopes, meta.CreatedAt, meta.ExpiresAt) {
		return Identity{}, ErrUnauthorized
	}
	if authz.IsImportClient(meta.ClientID) && !ImportTokenAllowed(meta.ClientID, meta.Scopes, meta.CreatedAt, meta.ExpiresAt) {
		return Identity{}, ErrUnauthorized
	}
	p := authz.Principal{Channel: "mcp", AccountID: meta.AccountID, ClientID: meta.ClientID, TokenID: meta.ID, Scopes: meta.Scopes}
	return Identity{Principal: p, ClientID: meta.ClientID, TokenID: meta.ID, CreatedAt: meta.CreatedAt, ExpiresAt: meta.ExpiresAt}, nil
}
