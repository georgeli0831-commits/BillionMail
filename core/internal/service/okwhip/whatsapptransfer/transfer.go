package whatsapptransfer

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
	"time"
)

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }
func digest(v any) string { sum := sha256.Sum256([]byte(encode(v))); return hex.EncodeToString(sum[:]) }
func priorTx(tx gdb.TX, actor sourcing.Actor, inputHash string) (Result, bool, error) {
	var out Result
	row, err := tx.GetOne(`SELECT input_hash,result FROM okwhip_whatsapp_acquisition_transfers WHERE actor_id=? AND idempotency_key=?`, actor.ID, actor.IdempotencyKey)
	if err != nil {
		return out, false, err
	}
	if row.IsEmpty() {
		return out, false, nil
	}
	if row["input_hash"].String() != inputHash {
		return out, true, whatsapp.ErrConflict
	}
	if json.Unmarshal(row["result"].Bytes(), &out) != nil {
		return out, true, whatsapp.ErrUnavailable
	}
	return out, true, nil
}
func (s *Store) Transfer(ctx context.Context, in Input, actor sourcing.Actor) (Result, error) {
	var out Result
	if !authz.WhatsAppAcquisitionAvailable() {
		return out, whatsappacquire.ErrDisabled
	}
	if s == nil || s.DB == nil || !actor.Owner || actor.Source != "ui" || actor.ID <= 0 {
		return out, authz.ErrActionDenied
	}
	if in.CompanyID <= 0 || in.CompanyVersion < 1 || in.ContactKind != "phone" && in.ContactKind != "whatsapp_url" || len(in.Canonical) > 2048 || len(actor.IdempotencyKey) < 8 || len(actor.IdempotencyKey) > 128 || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return out, whatsapp.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	inputHash := digest(in)
	found := false
	// Replay a historical decision without refreshing identity or consent.
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var err error
		out, found, err = priorTx(tx, actor, inputHash)
		if err != nil {
			return err
		}
		if found && actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, out)
		}
		return nil
	})
	if err != nil || found {
		return out, err
	}
	// Resolve the phone from server evidence; recheck inside the W1 transaction.
	var phone string
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		contact, err := selectedTx(ctx, tx, in)
		if err == nil {
			phone = contact.PhoneE164
		}
		return err
	})
	if err != nil {
		return Result{}, err
	}
	identityActor := actor
	identityActor.IdempotencyKey = "w2-transfer:" + digest(struct {
		Actor      int64
		Key, Input string
	}{actor.ID, actor.IdempotencyKey, inputHash})
	identityActor.AfterTx = func(ctx context.Context, tx gdb.TX, value any) error {
		// W1's advisory lock remains held through this hook and commit, so a
		// concurrent block/opt-out is visible before a new identity can commit.
		created, ok := value.(whatsapp.Mutation)
		if !ok {
			return whatsapp.ErrUnavailable
		}
		prior, exists, err := priorTx(tx, actor, inputHash)
		if err != nil {
			return err
		}
		if exists {
			out = prior
		} else {
			contact, err := selectedTx(ctx, tx, in)
			if err != nil {
				return err
			}
			if contact.PhoneE164 != phone || created.Identity.CompanyID != in.CompanyID || created.Identity.Phone != phone {
				return whatsapp.ErrConflict
			}
			n, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_identities WHERE company_id=? AND phone=? AND (blocked=TRUE OR consent_status='opted_out')`, in.CompanyID, phone)
			if err != nil {
				return err
			}
			if n > 0 {
				return whatsapp.ErrBlocked
			}
			out = Result{Identity: created.Identity, RelatedID: created.RelatedID, ReviewStatus: "pending_confirmation", Contact: contact}
			if _, err = tx.Exec(`INSERT INTO okwhip_whatsapp_acquisition_transfers(actor_id,idempotency_key,input_hash,company_id,company_version,identity_id,contact,result,created_at) VALUES (?,?,?,?,?,?,CAST(? AS JSONB),CAST(? AS JSONB),?)`, actor.ID, actor.IdempotencyKey, inputHash, in.CompanyID, in.CompanyVersion, created.Identity.ID, encode(contact), encode(out), time.Now().Unix()); err != nil {
				return err
			}
		}
		if !authz.WhatsAppAcquisitionAvailable() {
			return whatsappacquire.ErrDisabled
		}
		if actor.AfterTx != nil {
			return actor.AfterTx(ctx, tx, out)
		}
		return nil
	}
	_, err = whatsapp.NewStore(s.DB).CreateIdentity(ctx, whatsapp.IdentityInput{CompanyID: in.CompanyID, AccountRef: in.AccountRef, UserID: in.UserID, Phone: phone, DisplayName: in.DisplayName, Notes: in.Notes}, identityActor)
	if err != nil {
		return Result{}, err
	}
	return out, nil
}
