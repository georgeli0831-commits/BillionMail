package agent

import (
	"errors"
	"net/http"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type Error struct {
	Code   string
	Status int
}

func (e *Error) Error() string { return "agent request refused: " + e.Code }
func Code(err error) string {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	if errors.Is(err, authz.ErrActionDenied) {
		return "FORBIDDEN"
	}
	return "UNAVAILABLE"
}
func HTTPStatus(err error) int {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Status
	}
	if errors.Is(err, authz.ErrActionDenied) {
		return http.StatusForbidden
	}
	return http.StatusServiceUnavailable
}

var (
	ErrDisabled     = &Error{"DISABLED", http.StatusNotFound}
	ErrUnauthorized = &Error{"UNAUTHORIZED", http.StatusUnauthorized}
	ErrForbidden    = &Error{"FORBIDDEN", http.StatusForbidden}
	ErrInvalid      = &Error{"INVALID_ARGUMENT", http.StatusBadRequest}
	ErrConflict     = &Error{"CONFLICT", http.StatusConflict}
	ErrUnavailable  = &Error{"UNAVAILABLE", http.StatusServiceUnavailable}
	ErrRateLimited  = &Error{"RATE_LIMITED", http.StatusTooManyRequests}
)

type Identity struct {
	Principal authz.Principal
	TokenID   int64
	ClientID  string
	CreatedAt int64
	ExpiresAt int64
}
type TokenMetadata struct {
	ID         int64    `json:"id"`
	ClientID   string   `json:"client_id"`
	AccountID  int64    `json:"account_id"`
	Scopes     []string `json:"scopes"`
	CreatedAt  int64    `json:"created_at"`
	ExpiresAt  int64    `json:"expires_at"`
	RevokedAt  int64    `json:"revoked_at"`
	LastUsedAt int64    `json:"last_used_at"`
}
type IssueInput struct {
	ClientID       string   `json:"client_id"`
	Scopes         []string `json:"scopes"`
	ValidDays      int      `json:"valid_days"`
	Confirm        bool     `json:"confirm"`
	IdempotencyKey string   `json:"idempotency_key"`
}
type IssuedToken struct {
	TokenMetadata
	Token   string `json:"token,omitempty"`
	Created bool   `json:"created"`
}
type RevokeInput struct {
	ID             int64  `json:"id"`
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key"`
}
type RevokeResult struct {
	ID      int64 `json:"id"`
	Revoked bool  `json:"revoked"`
}
type Call struct {
	ID       int64
	ClientID string
	TokenID  int64
	Tool     string
}
