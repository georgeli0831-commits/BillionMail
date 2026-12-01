package database_initialization

import (
	"billionmail-core/internal/service/okwhip/whatsappcloud"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Okwhip modification, 2026-12-01: WhatsApp Cloud API inbox/outbound/status
// tables are additive and empty; nothing is received until the owner configures it.
func init() {
	registerHandler(func() {
		recordInitializationError("WhatsAppCloud", initializeWhatsAppCloud(context.Background(), g.DB()))
	})
}

func initializeWhatsAppCloud(ctx context.Context, db gdb.DB) error {
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range whatsappcloud.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
