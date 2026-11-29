package database_initialization

import (
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if whatsapp.Enabled() {
			recordInitializationError("W1", initializeWhatsApp(context.Background(), g.DB()))
		}
	})
}
func initializeWhatsApp(ctx context.Context, db gdb.DB) error {
	if !whatsapp.Enabled() {
		return nil
	}
	if err := whatsapp.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing WhatsApp workspace database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range whatsapp.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
