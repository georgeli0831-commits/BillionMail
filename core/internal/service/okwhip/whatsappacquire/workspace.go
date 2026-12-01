package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
)

// One statement observes identity totals, ten display summaries and all task
// counts together. Counts cover every identity, including those outside the list.
func workspace(tx gdb.TX, companyID, now int64) ([]Identity, int, Followup, error) {
	archive, err := auditarchive.PresentTX(tx)
	if err != nil {
		return nil, 0, Followup{}, err
	}
	// The ten summaries leave out archived duplicates unless blocked or opted
	// out; the total and task counts still cover every identity.
	row, err := tx.GetOne(`SELECT
 (SELECT COUNT(*) FROM okwhip_whatsapp_identities WHERE company_id=?) AS identity_total,
 COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM
  (SELECT id,version,display_name,phone,consent_status,blocked FROM okwhip_whatsapp_identities w WHERE company_id=? AND (blocked OR consent_status='opted_out' OR `+auditarchive.Clause(archive, auditarchive.WhatsApp, "w.id")+`) ORDER BY id LIMIT 10) x),'[]'::jsonb) AS identities,
 COUNT(*) FILTER(WHERE t.status='open') AS open_count,
 COUNT(*) FILTER(WHERE t.status='open' AND t.due_at>0 AND t.due_at<?) AS overdue_count,
 COUNT(*) FILTER(WHERE t.status='done') AS done_count
 FROM okwhip_whatsapp_tasks t JOIN okwhip_whatsapp_identities i ON i.id=t.identity_id WHERE i.company_id=?`, companyID, companyID, now, companyID)
	if err != nil {
		return nil, 0, Followup{}, err
	}
	identities := []Identity{}
	if err := json.Unmarshal(row["identities"].Bytes(), &identities); err != nil {
		return nil, 0, Followup{}, err
	}
	return identities, row["identity_total"].Int(), Followup{OpenCount: row["open_count"].Int(), OverdueCount: row["overdue_count"].Int(), DoneCount: row["done_count"].Int()}, nil
}
