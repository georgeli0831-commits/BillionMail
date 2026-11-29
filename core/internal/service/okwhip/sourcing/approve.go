package sourcing

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// Approval uses the immutable strategy/group the candidate entered under. The
// current strategy must remain active; later edits do not strand old candidates.
func approvalStrategyTx(tx gdb.TX, company Company) (Strategy, error) {
	current, err := tx.GetOne(`SELECT status FROM okwhip_sourcing_strategies WHERE id=? FOR SHARE`, company.StrategyID)
	if err != nil {
		return Strategy{}, err
	}
	if current.IsEmpty() || current["status"].String() != "active" {
		return Strategy{}, ErrApproval
	}
	row, err := tx.GetOne(`SELECT strategy_id AS id,version,name,status,config,created_at,updated_at FROM okwhip_sourcing_strategy_versions WHERE strategy_id=? AND version=?`, company.StrategyID, company.StrategyVersion)
	if err != nil {
		return Strategy{}, err
	}
	return strategyFromRow(row)
}

// Match all case/IDN variants of this local part, then normalize in Go. The
// bounded fail-closed scan prevents reactivating an older group opt-out written
// under different case or a Unicode spelling of its domain.
func originalContactTx(tx gdb.TX, groupID int64, email string) (int64, error) {
	prefix := email[:strings.LastIndexByte(email, '@')+1]
	rows, err := tx.GetAll(`SELECT id,email,active FROM bm_contacts WHERE group_id=? AND strpos(lower(email),?)>0 AND (strpos(lower(email),?)>0 OR octet_length(email)<>char_length(email)) ORDER BY id LIMIT 101 FOR UPDATE`, groupID, prefix, email)
	if err != nil {
		return 0, err
	}
	if len(rows) > 100 {
		return 0, ErrApproval
	}
	var existingID int64
	for _, row := range rows {
		key, err := suppression.Normalize("email", row["email"].String())
		if err != nil || key != email {
			continue
		}
		if row["active"].Int() == 0 {
			return 0, ErrApproval
		}
		if existingID == 0 {
			existingID = row["id"].Int64()
		}
	}
	if existingID > 0 {
		return existingID, nil
	}
	row, err := tx.GetOne(`INSERT INTO bm_contacts(email,group_id,active,status,create_time) VALUES (?,?,1,1,?) RETURNING id`, email, groupID, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return row["id"].Int64(), nil
}

func approvalContactTx(ctx context.Context, tx gdb.TX, companyID, contactID int64) (ContactInput, error) {
	row, err := tx.GetOne(`SELECT data FROM okwhip_sourcing_contacts WHERE id=? AND company_id=? FOR UPDATE`, contactID, companyID)
	if err != nil {
		return ContactInput{}, err
	}
	if row.IsEmpty() {
		return ContactInput{}, ErrApproval
	}
	var contact ContactInput
	if err := json.Unmarshal(row["data"].Bytes(), &contact); err != nil {
		return contact, err
	}
	contact, err = validateContact(contact)
	if err != nil || contact.VerificationStatus != "valid" || contact.EmailSourceURL == "" {
		return contact, ErrApproval
	}
	if err := suppression.CheckTx(ctx, tx, contact.Email); err != nil {
		return contact, err
	}
	return contact, nil
}

func (s *Store) Approve(ctx context.Context, companyID int64, expectedVersion int, contactID int64, confirmed bool, actor Actor) (CompanyDetail, error) {
	if !actor.Owner || !confirmed || contactID <= 0 {
		return CompanyDetail{}, ErrApproval
	}
	request := struct {
		CompanyID int64
		Version   int
		ContactID int64
		Confirmed bool
	}{companyID, expectedVersion, contactID, confirmed}
	return mutate(ctx, s, "company_approve", request, actor, func(ctx context.Context, tx gdb.TX) (CompanyDetail, error) {
		company, err := editableCompany(tx, companyID, expectedVersion)
		if err != nil {
			return CompanyDetail{}, err
		}
		if company.Status == "excluded" || company.EntityRole != "buyer" || company.CompanyType == "unknown" {
			return CompanyDetail{}, ErrApproval
		}
		if err := clearExclusionsTx(tx, companyID); err != nil {
			return CompanyDetail{}, err
		}
		blocked, err := domainSuppressedTx(tx, company.Domain)
		if err != nil {
			return CompanyDetail{}, err
		}
		if blocked {
			return CompanyDetail{}, ErrApproval
		}
		strategy, err := approvalStrategyTx(tx, company)
		if err != nil {
			return CompanyDetail{}, err
		}
		if err := existingGroup(ctx, tx, strategy.Config.GroupID); err != nil {
			return CompanyDetail{}, err
		}
		contact, err := approvalContactTx(ctx, tx, companyID, contactID)
		if err != nil {
			return CompanyDetail{}, err
		}
		originalID, err := originalContactTx(tx, strategy.Config.GroupID, contact.Email)
		if err != nil {
			return CompanyDetail{}, err
		}
		now := time.Now().Unix()
		row, err := tx.GetOne(`INSERT INTO okwhip_sourcing_prospects(company_id,contact_id,group_id,original_contact_id,email,email_source_url,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?) RETURNING id`, companyID, contactID, strategy.Config.GroupID, originalID, contact.Email, contact.EmailSourceURL, now, now)
		if err != nil {
			return CompanyDetail{}, err
		}
		if _, err := tx.Exec(`UPDATE okwhip_sourcing_companies SET version=version+1,status='approved',prospect_id=?,updated_at=? WHERE id=?`, row["id"].Int64(), now, companyID); err != nil {
			return CompanyDetail{}, err
		}
		return detailTx(ctx, tx, companyID)
	})
}
