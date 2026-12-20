package outreach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

const maxCompanyContacts = 50000

// No email, customer name, free text or group name leaves this lookup.
// The authorized owner already has their group names via QuickGroups.
type amandaCompanyRow struct {
	Key       string `json:"key"`
	CompanyID int64  `json:"company_id"` // 0 means ambiguous
	amandaCompanyHistory
}

type amandaCompanyHistory struct {
	SentAt       int64 `json:"sent_at,omitempty"`
	ReceivedAt   int64 `json:"received_at,omitempty"`
	Inquiry      bool  `json:"inquiry_group,omitempty"`
	Quoted       bool  `json:"quoted_group,omitempty"`
	Deal         bool  `json:"deal_group,omitempty"`
	Returning    bool  `json:"returning_group,omitempty"`
	OwnerGroup   int64 `json:"owner_group,omitempty"`
	OwnerVersion int64 `json:"owner_version,omitempty"`
	Conflict     bool  `json:"owner_conflict,omitempty"`
}

func (h *amandaCompanyHistory) merge(r gdb.Record) {
	h.SentAt = max(h.SentAt, r["sent_at"].Int64())
	h.ReceivedAt = max(h.ReceivedAt, r["received_at"].Int64())
	h.Inquiry = h.Inquiry || r["inquiry"].Bool()
	h.Quoted = h.Quoted || r["quoted"].Bool()
	h.Deal = h.Deal || r["deal"].Bool()
	h.Returning = h.Returning || r["returning_customer"].Bool()
	if group := r["owner_group"].Int64(); !h.Conflict && group > 0 {
		if r["owners"].Int() > 1 || h.OwnerGroup > 0 && h.OwnerGroup != group {
			h.OwnerGroup, h.OwnerVersion, h.Conflict = 0, 0, true
		} else {
			h.OwnerGroup, h.OwnerVersion = group, r["owner_version"].Int64()
		}
	}
}

// This is an informational, owner-scoped snapshot. Never join by domain,
// company name or spreadsheet hints. Reuse the inbox envelope checks and
// never read subjects, bodies or the operator's notes.
func amandaCompanyIndex(ctx context.Context, db gdb.DB, actor int64, sender, salt string) []amandaCompanyRow {
	archive, err := auditarchive.PresentDB(ctx, db)
	if err != nil {
		return nil
	}
	visible := auditarchive.Clause(archive, auditarchive.Company, "c.id") + " AND " +
		auditarchive.Clause(archive, auditarchive.CompanyContact, "sc.id")
	rows, err := db.GetAll(ctx, `WITH contacts AS (
 SELECT lower(btrim(sc.email)) AS email, c.id AS company_id
 FROM okwhip_sourcing_contacts sc JOIN okwhip_sourcing_companies c ON c.id=sc.company_id
 WHERE btrim(sc.email)<>'' AND `+visible+` LIMIT ?
), sent AS (
 SELECT email, max(sent_at) sent_at FROM okwhip_outreach_deliveries
 WHERE actor=? AND mailbox=? AND state='accepted' GROUP BY email
), received AS (
 SELECT root.email, max(m.stamp) received_at`+amandaInboxScope+`
 AND m.direction='in' GROUP BY root.email
), tags AS (
 SELECT gm.email_key AS email, bool_or(g.name='官网询盘') inquiry, bool_or(g.name='已报价') quoted,
 bool_or(g.name='已成交') deal, bool_or(g.name='老客户') returning_customer,
 count(*) FILTER(WHERE g.name LIKE '负责人 · _%') owners,
 max(g.id) FILTER(WHERE g.name LIKE '负责人 · _%') owner_group,
 max(g.version) FILTER(WHERE g.name LIKE '负责人 · _%') owner_version
 FROM okwhip_amanda_groups g JOIN okwhip_amanda_group_members gm ON gm.group_id=g.id
 WHERE g.actor=? AND (g.name IN ('官网询盘','已报价','已成交','老客户') OR g.name LIKE '负责人 · _%')
 GROUP BY gm.email_key
)
 SELECT email, company_id, sent_at, received_at, inquiry, quoted, deal, returning_customer, owners, owner_group, owner_version
 FROM contacts LEFT JOIN sent USING(email) LEFT JOIN received USING(email) LEFT JOIN tags USING(email)`,
		maxCompanyContacts+1, actor, sender, actor, sender, actor)
	if err != nil || len(rows) > maxCompanyContacts {
		return nil // Never show a truncated company graph as definitive.
	}
	return linkAmandaContacts(ctx, rows, salt)
}

func linkAmandaContacts(ctx context.Context, rows gdb.Result, salt string) []amandaCompanyRow {
	// Resolve aliases and ambiguity before rolling up any history. An
	// address used by two companies contributes to neither company's totals.
	links := make(map[string]int64, len(rows))
	emails := make([]string, len(rows))
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil
		}
		email, err := suppression.Normalize("email", row["email"].String())
		if err != nil {
			continue
		}
		emails[i] = email
		id := row["company_id"].Int64()
		if prior, found := links[email]; found && prior != id {
			id = 0
		}
		links[email] = id
	}
	history := make(map[int64]amandaCompanyHistory)
	for i, email := range emails {
		if id := links[email]; id > 0 {
			item := history[id]
			item.merge(rows[i])
			history[id] = item
		}
	}
	result := make([]amandaCompanyRow, 0, len(links))
	for email, id := range links {
		if ctx.Err() != nil {
			return nil
		}
		digest := sha256.Sum256([]byte(salt + ":" + email))
		result = append(result, amandaCompanyRow{Key: hex.EncodeToString(digest[:]), CompanyID: id, amandaCompanyHistory: history[id]})
	}
	return result
}
