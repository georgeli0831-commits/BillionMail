package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) CreateIdentity(ctx context.Context, input IdentityInput, actor sourcing.Actor) (Mutation, error) {
	input, err := validateIdentity(input)
	if err != nil {
		return Mutation{}, err
	}
	return s.mutate(ctx, "identity_create", input, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		if _, err := companyTx(tx, input.CompanyID); err != nil {
			return Mutation{}, err
		}
		n, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_identities WHERE account_ref=? AND (user_id=? OR (?<>'' AND phone=?))`, input.AccountRef, input.UserID, input.Phone, input.Phone)
		if err != nil {
			return Mutation{}, err
		}
		if n > 0 {
			return Mutation{}, ErrConflict
		}
		now := time.Now().Unix()
		row, err := tx.GetOne(`INSERT INTO okwhip_whatsapp_identities(company_id,account_ref,user_id,phone,display_name,notes,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?) RETURNING id`, input.CompanyID, input.AccountRef, input.UserID, input.Phone, input.DisplayName, input.Notes, now, now)
		if err != nil {
			return Mutation{}, err
		}
		id := row["id"].Int64()
		if _, err := eventTx(tx, id, "identity_created", NoteInput{Direction: "note", Text: "人工登记渠道身份；尚未平台核验，WhatsApp同意状态未知"}, id, actor); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, id)
	})
}

func (s *Store) UpdateIdentity(ctx context.Context, id int64, version int, input ProfileInput, actor sourcing.Actor) (Mutation, error) {
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if id <= 0 || version < 1 || !validProfile(input) {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "identity_update", struct {
		ID      int64
		Version int
		Input   ProfileInput
	}{id, version, input}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		current, _, err := identityTx(tx, id, version, true)
		if err != nil {
			return Mutation{}, err
		}
		if current.CompanyID != input.CompanyID && !actor.Owner {
			return Mutation{}, ErrForbidden
		}
		if _, err := companyTx(tx, input.CompanyID); err != nil {
			return Mutation{}, err
		}
		consent, source, at, declared := current.ConsentStatus, current.ConsentSource, current.ConsentAt, current.ConsentDeclaredBy
		if current.CompanyID != input.CompanyID && consent == "opted_in" {
			consent, source, at, declared = "unknown", "company_association_changed", time.Now().Unix(), actor.Label
		}
		if _, err := tx.Exec(`UPDATE okwhip_whatsapp_identities SET company_id=?,display_name=?,notes=?,consent_status=?,consent_source=?,consent_at=?,consent_declared_by=? WHERE id=?`, input.CompanyID, input.DisplayName, input.Notes, consent, source, at, declared, id); err != nil {
			return Mutation{}, err
		}
		if err := bumpIdentity(tx, id); err != nil {
			return Mutation{}, err
		}
		if _, err := eventTx(tx, id, "identity_updated", NoteInput{Direction: "note", Text: "人工更新公司关联或身份资料；渠道账号与用户参考标识保持不变"}, id, actor); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, id)
	})
}

func (s *Store) SetConsent(ctx context.Context, id int64, version int, input ConsentInput, actor sourcing.Actor) (Mutation, error) {
	input.Source = strings.TrimSpace(input.Source)
	if id <= 0 || version < 1 || !oneOf(input.Status, "unknown", "opted_in", "opted_out") || !bounded(input.Source, 1, 1000) || input.At <= 0 || !validTime(input.At, false) {
		return Mutation{}, ErrInvalid
	}
	if input.Status != "opted_out" && !actor.Owner {
		return Mutation{}, ErrForbidden
	}
	return s.mutate(ctx, "consent_set", struct {
		ID      int64
		Version int
		Input   ConsentInput
	}{id, version, input}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		current, _, err := identityTx(tx, id, version, true)
		if err != nil {
			return Mutation{}, err
		}
		if current.ConsentStatus == "opted_out" && input.Status != "opted_out" {
			return Mutation{}, ErrForbidden
		}
		if current.Blocked && input.Status == "opted_in" {
			return Mutation{}, ErrBlocked
		}
		if _, err := tx.Exec(`UPDATE okwhip_whatsapp_identities SET consent_status=?,consent_source=?,consent_at=?,consent_declared_by=? WHERE id=?`, input.Status, input.Source, input.At, actor.Label, id); err != nil {
			return Mutation{}, err
		}
		if err := bumpIdentity(tx, id); err != nil {
			return Mutation{}, err
		}
		text := "人工登记渠道同意状态：" + input.Status + "；声明来源：" + input.Source
		if _, err := eventTx(tx, id, "consent_recorded", NoteInput{Direction: "note", Text: text, OccurredAt: input.At}, id, actor); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, id)
	})
}

func (s *Store) Block(ctx context.Context, id int64, version int, reason string, actor sourcing.Actor) (Mutation, error) {
	reason = strings.TrimSpace(reason)
	if id <= 0 || version < 1 || !bounded(reason, 1, 500) {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "identity_block", struct {
		ID      int64
		Version int
		Reason  string
	}{id, version, reason}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		identity, _, err := identityTx(tx, id, version, true)
		if err != nil {
			return Mutation{}, err
		}
		if !identity.Blocked {
			if _, err := tx.Exec(`UPDATE okwhip_whatsapp_identities SET blocked=TRUE,block_reason=? WHERE id=?`, reason, id); err != nil {
				return Mutation{}, err
			}
			if err := bumpIdentity(tx, id); err != nil {
				return Mutation{}, err
			}
			if _, err := eventTx(tx, id, "identity_blocked", NoteInput{Direction: "note", Text: reason}, id, actor); err != nil {
				return Mutation{}, err
			}
		}
		return mutationTx(tx, id, id)
	})
}
