package database_initialization

import (
	"billionmail-core/internal/service/okwhip/mailprovider"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Okwhip modification, 2026-12-01: the HTTPS mail dispatch ledger is additive
// and empty; it is only written while the HTTPS provider is switched on.
func init() {
	registerHandler(func() {
		recordInitializationError("MailHTTPSDispatch", initializeMailHTTPSDispatch(context.Background(), g.DB()))
	})
}

func initializeMailHTTPSDispatch(ctx context.Context, db gdb.DB) error {
	for _, statement := range mailprovider.SchemaStatements() {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
