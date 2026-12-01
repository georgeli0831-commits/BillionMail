// Package auditarchive lets other modules hide records that the customer
// audit module archived. It has no dependencies on that module, so any list
// query can use it without an import cycle.
//
// Archive is logical: rows are never deleted or edited. Hiding applies only
// to lists and candidate pickers. Reads by id, exports, suppression, and send
// eligibility are unchanged.
package auditarchive

import (
	"context"
	"fmt"

	"github.com/gogf/gf/v2/database/gdb"
)

// Kinds match customeraudit's kind constants. They are repeated here instead
// of imported so this package stays a leaf.
const (
	Company        = "company"
	Prospect       = "prospect"
	CompanyContact = "company_contact"
	Contact        = "contact"
	WhatsApp       = "whatsapp_identity"
)

const table = "okwhip_customer_audit_archive"

const existsSQL = `SELECT to_regclass('` + table + `') IS NOT NULL`

// Clause returns a SQL condition that is true for rows that are not actively
// archived. column must be a trusted column reference such as "c.id". When
// the archive table does not exist, the condition is TRUE so nothing is
// hidden.
func Clause(present bool, kind, column string) string {
	if !present {
		return "TRUE"
	}
	switch kind {
	case Company, Prospect, CompanyContact, Contact, WhatsApp:
	default:
		panic(fmt.Sprintf("auditarchive: unknown kind %q", kind))
	}
	return `NOT EXISTS(SELECT 1 FROM ` + table + ` audit_archive WHERE audit_archive.kind='` + kind + `' AND audit_archive.entity_id=` + column + ` AND audit_archive.active)`
}

// PresentDB reports whether the archive table exists.
func PresentDB(ctx context.Context, db gdb.DB) (bool, error) {
	value, err := db.GetValue(ctx, existsSQL)
	if err != nil {
		return false, err
	}
	return value.Bool(), nil
}

// PresentTX reports whether the archive table exists, inside tx.
func PresentTX(tx gdb.TX) (bool, error) {
	value, err := tx.GetValue(existsSQL)
	if err != nil {
		return false, err
	}
	return value.Bool(), nil
}
