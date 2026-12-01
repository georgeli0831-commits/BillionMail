package whatsapp

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// SendTarget is what the official send path may use from the workspace: the
// identity's own recorded number and one of its saved text drafts.
type SendTarget struct {
	IdentityID int64
	Phone      string
	Text       string
}

// SendTargetTx applies the same contact policy as drafting (workspace
// blocked, WhatsApp opted out, company excluded, company domain suppressed)
// under the suppression lock, then requires a recorded number and a saved
// text draft that belongs to this identity. Okwhip modification, 2026-12-01.
func (s *Store) SendTargetTx(ctx context.Context, tx gdb.TX, identityID, draftID int64) (SendTarget, error) {
	if err := s.ready(); err != nil {
		return SendTarget{}, err
	}
	if identityID <= 0 || draftID <= 0 {
		return SendTarget{}, ErrInvalid
	}
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, workspaceLock); err != nil {
		return SendTarget{}, safeError(err)
	}
	identity, _, err := identityTx(tx, identityID, 0, true)
	if err != nil {
		return SendTarget{}, safeError(err)
	}
	if !identity.DraftAllowed || identity.ConsentStatus == "opted_out" {
		return SendTarget{}, ErrBlocked
	}
	if identity.Phone == "" || !phonePattern.MatchString(identity.Phone) {
		return SendTarget{}, ErrForbidden
	}
	row, err := tx.GetOne(`SELECT kind,text FROM okwhip_whatsapp_drafts WHERE id=? AND identity_id=? AND status='draft' AND purpose='service'`, draftID, identityID)
	if err != nil {
		return SendTarget{}, safeError(err)
	}
	if row.IsEmpty() {
		return SendTarget{}, ErrNotFound
	}
	if row["kind"].String() != "text" || row["text"].String() == "" {
		return SendTarget{}, ErrInvalid
	}
	return SendTarget{IdentityID: identityID, Phone: identity.Phone, Text: row["text"].String()}, nil
}
