package database_initialization

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if suppression.Enabled() {
			recordInitializationError("U1", initializeU1(context.Background(), g.DB()))
		}
	})
}

func initializeU1(ctx context.Context, db gdb.DB) error {
	if !suppression.Enabled() {
		return nil
	}
	if err := suppression.ValidateConfig(); err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range suppression.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
