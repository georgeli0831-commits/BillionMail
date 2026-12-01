package database_initialization

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if !sourcing.Enabled() {
			return
		}
		err := g.DB().Transaction(context.Background(), func(ctx context.Context, tx gdb.TX) error { return customerbatch.BackfillTx(tx) })
		recordInitializationError("customer batches", err)
	})
}
