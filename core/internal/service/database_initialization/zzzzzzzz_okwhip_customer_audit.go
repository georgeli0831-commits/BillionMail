package database_initialization

import (
	"billionmail-core/internal/service/okwhip/customeraudit"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Okwhip modification, 2026-12-01: customer data audit tables are additive
// and empty; they reference only their own rows. The sourcing and WhatsApp
// tables they read are created by their own initializers.
func init() {
	registerHandler(func() {
		recordInitializationError("CustomerAudit", initializeCustomerAudit(context.Background(), g.DB()))
	})
}

func initializeCustomerAudit(ctx context.Context, db gdb.DB) error {
	for _, statement := range customeraudit.SchemaStatements() {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
