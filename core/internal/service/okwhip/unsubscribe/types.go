package unsubscribe

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrDisabled               = errors.New("U2 issuance is disabled")
	ErrUnknownToken           = errors.New("unsubscribe token is unknown")
	ErrExpiredToken           = errors.New("unsubscribe token has expired")
	ErrRecipientProofRequired = errors.New("a recipient unsubscribe link is required")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// The cause is available for classification, never for public logging: database
// drivers may put query values in their errors. Error itself is safe to log.
type UnavailableError struct{ Err error }

func (e *UnavailableError) Error() string { return "unsubscribe service temporarily unavailable" }
func (e *UnavailableError) Unwrap() error { return e.Err }
func IsUnavailable(err error) bool {
	var unavailable *UnavailableError
	return errors.As(err, &unavailable)
}

type RateLimitError struct{}

func (*RateLimitError) Error() string { return "unsubscribe request limit reached" }

type Reference struct {
	Recipient     string
	GroupID       int64
	APITemplateID int64
	TaskID        int64
	LogID         int64
	ItemID        int64
	Provenance    string
}

type Link struct {
	Token     string
	URL       string
	ExpiresAt time.Time
}

type Result struct {
	Entry    suppression.Entry
	Existing bool
}

// Mutation runs in the policy transaction after the exclusive gate, before
// commit. It must lock and update only the exact referenced group/contact rows.
type Mutation func(context.Context, gdb.TX, Reference) error

type Store struct {
	DB     gdb.DB
	random func([]byte) (int, error)
	now    func() time.Time
}

func New(db gdb.DB) *Store { return &Store{DB: db} }
func (s *Store) currentTime() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}
