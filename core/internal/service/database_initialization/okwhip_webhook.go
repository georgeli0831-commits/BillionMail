// Okwhip modification, 2026-11-29: BM2 migrations fail startup on error.
package database_initialization

import (
	"billionmail-core/internal/service/okwhip/webhook"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		recordInitializationError("BM2", initializeBM2(context.Background(), g.DB()))
	})
}

func initializeBM2(ctx context.Context, db gdb.DB) error {
	if !webhook.Enabled() {
		return nil
	}
	for _, statement := range webhook.SchemaStatements() {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
