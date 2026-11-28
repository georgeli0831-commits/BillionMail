package database_initialization

import (
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"context"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if unsubscribe.Enabled() {
			recordInitializationError("U2", initializeU2(context.Background(), g.DB()))
		}
	})
}

func initializeU2(ctx context.Context, db gdb.DB) error {
	if !unsubscribe.Enabled() {
		return nil
	}
	if err := unsubscribe.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing U2 initialization database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range unsubscribe.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
