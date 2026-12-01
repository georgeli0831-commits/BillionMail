package whatsapp

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"context"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

func identityFromRow(row gdb.Record) Identity {
	identity := Identity{ID: row["id"].Int64(), Version: row["version"].Int(), IdentityInput: IdentityInput{CompanyID: row["company_id"].Int64(), AccountRef: row["account_ref"].String(), UserID: row["user_id"].String(), Phone: row["phone"].String(), DisplayName: row["display_name"].String(), Notes: row["notes"].String()}, ConsentStatus: row["consent_status"].String(), ConsentSource: row["consent_source"].String(), ConsentAt: row["consent_at"].Int64(), ConsentDeclaredBy: row["consent_declared_by"].String(), Blocked: row["blocked"].Bool(), BlockReason: row["block_reason"].String(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
	// These fields are reserved for verified provider events. W1a never derives
	// an official 24-hour window from a manually claimed inbound note.
	identity.OfficialWindowStatus = "unknown"
	return identity
}

func companyTx(tx gdb.TX, id int64) (Company, error) {
	row, err := tx.GetOne(`SELECT id,version,name,domain,status FROM okwhip_sourcing_companies WHERE id=? FOR SHARE`, id)
	if err != nil {
		return Company{}, err
	}
	if row.IsEmpty() {
		return Company{}, ErrNotFound
	}
	company := Company{ID: id, Version: row["version"].Int(), Name: row["name"].String(), Domain: row["domain"].String(), Status: row["status"].String()}
	if company.Domain != "" {
		n, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_suppressions WHERE kind='domain' AND (value=? OR right(?,length(value)+1)='.'||value)`, company.Domain, company.Domain)
		if err != nil {
			return Company{}, err
		}
		company.DomainSuppressed = n > 0
	}
	return company, nil
}

func policy(identity Identity, company Company) Identity {
	switch {
	case identity.Blocked:
		identity.DraftBlockReason = "whatsapp_blocked"
	case identity.ConsentStatus == "opted_out":
		identity.DraftBlockReason = "whatsapp_opted_out"
	case company.Status == "excluded":
		identity.DraftBlockReason = "company_excluded"
	case company.DomainSuppressed:
		identity.DraftBlockReason = "company_domain_suppressed"
	}
	identity.DraftAllowed = identity.DraftBlockReason == ""
	return identity
}

func identityTx(tx gdb.TX, id int64, version int, write bool) (Identity, Company, error) {
	query := `SELECT * FROM okwhip_whatsapp_identities WHERE id=? FOR SHARE`
	if write {
		query = `SELECT * FROM okwhip_whatsapp_identities WHERE id=? FOR UPDATE`
	}
	row, err := tx.GetOne(query, id)
	if err != nil {
		return Identity{}, Company{}, err
	}
	if row.IsEmpty() {
		return Identity{}, Company{}, ErrNotFound
	}
	identity := identityFromRow(row)
	if version > 0 && identity.Version != version {
		return Identity{}, Company{}, ErrConflict
	}
	company, err := companyTx(tx, identity.CompanyID)
	return policy(identity, company), company, err
}

func mutationTx(tx gdb.TX, id, related int64) (Mutation, error) {
	identity, _, err := identityTx(tx, id, 0, false)
	return Mutation{Identity: identity, RelatedID: related}, err
}

func (s *Store) read(ctx context.Context, fn func(context.Context, gdb.TX) error) error {
	if err := s.ready(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
	return safeError(err)
}

func (s *Store) Get(ctx context.Context, id int64) (Detail, error) {
	var detail Detail
	if id <= 0 {
		return detail, ErrInvalid
	}
	err := s.read(ctx, func(ctx context.Context, tx gdb.TX) error {
		var err error
		detail.Identity, detail.Company, err = identityTx(tx, id, 0, false)
		if err != nil {
			return err
		}
		if detail.Timeline, err = timelineTx(tx, id, 50, 0); err != nil {
			return err
		}
		if detail.Drafts, err = draftsTx(tx, id, 50, 0); err != nil {
			return err
		}
		detail.Tasks, err = tasksTx(tx, id, "", 50, 0)
		return err
	})
	if err != nil {
		return Detail{}, err
	}
	return detail, nil
}

func (s *Store) List(ctx context.Context, input ListInput) (Page[Identity], error) {
	page := Page[Identity]{List: []Identity{}}
	if input.CompanyID < 0 || !bounded(input.Query, 0, 200) || !oneOf(input.ConsentStatus, "", "unknown", "opted_in", "opted_out") || !validPage(input.Limit, input.Offset) {
		return page, ErrInvalid
	}
	input.Query = strings.ToLower(strings.TrimSpace(input.Query))
	err := s.read(ctx, func(ctx context.Context, tx gdb.TX) error {
		archive, err := auditarchive.PresentTX(tx)
		if err != nil {
			return err
		}
		where := ` WHERE (?=0 OR company_id=?) AND (?='' OR consent_status=?) AND
 (?=FALSE OR blocked=TRUE OR consent_status='opted_out' OR EXISTS(
 SELECT 1 FROM okwhip_sourcing_companies c WHERE c.id=okwhip_whatsapp_identities.company_id AND
 (c.status='excluded' OR EXISTS(SELECT 1 FROM okwhip_suppressions p WHERE p.kind='domain' AND c.domain<>'' AND (p.value=c.domain OR right(c.domain,length(p.value)+1)='.'||p.value)))))
 AND strpos(lower(display_name||' '||account_ref||' '||user_id||' '||phone),?)>0
 AND (blocked=TRUE OR consent_status='opted_out' OR ` + auditarchive.Clause(archive, auditarchive.WhatsApp, "okwhip_whatsapp_identities.id") + `)`
		// Archived duplicates are hidden, but a blocked or opted-out identity
		// always stays listed so its opt-out remains visible.
		args := []any{input.CompanyID, input.CompanyID, input.ConsentStatus, input.ConsentStatus, input.BlockedOnly, input.Query}
		rows, err := tx.GetAll(`SELECT * FROM okwhip_whatsapp_identities`+where+` ORDER BY updated_at DESC,id DESC LIMIT ? OFFSET ? FOR SHARE`, append(args, input.Limit, input.Offset)...)
		if err != nil {
			return err
		}
		for _, row := range rows {
			identity := identityFromRow(row)
			company, err := companyTx(tx, identity.CompanyID)
			if err != nil {
				return err
			}
			page.List = append(page.List, policy(identity, company))
		}
		count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_identities`+where, args...)
		page.Total = int(count)
		return err
	})
	if err != nil {
		return Page[Identity]{List: []Identity{}}, err
	}
	return page, nil
}
