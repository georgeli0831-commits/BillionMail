package database_initialization

import (
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if whatsappacquire.Enabled() {
			recordInitializationError("W2", initializeAcquisition(context.Background(), g.DB()))
		}
	})
}
func initializeAcquisition(ctx context.Context, db gdb.DB) error {
	if !whatsappacquire.Enabled() {
		return nil
	}
	if err := whatsappacquire.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing WhatsApp acquisition database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range append(whatsappacquire.SchemaStatements(), whatsapptransfer.SchemaStatements()...) {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
