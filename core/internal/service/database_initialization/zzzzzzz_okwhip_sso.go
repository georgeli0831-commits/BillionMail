package database_initialization

import (
	"billionmail-core/internal/service/okwhip/sso"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Okwhip modification, 2026-11-30: the identity binding table is additive and
// empty by default; it never changes existing accounts, keys or data.
func init() {
	registerHandler(func() {
		recordInitializationError("SSO", initializeSSO(context.Background(), g.DB()))
	})
}

func initializeSSO(ctx context.Context, db gdb.DB) error {
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range sso.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
