// Okwhip modification, 2026-11-28: opt-in BM1 schema, after batch-mail tables.
package database_initialization

import (
	"billionmail-core/internal/service/okwhip"
	"context"

	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if !okwhip.Enabled() {
			return
		}
		ctx := context.Background()
		for _, statement := range okwhip.SchemaStatements() {
			if _, err := g.DB().Exec(ctx, statement); err != nil {
				g.Log().Error(ctx, "BM1 schema initialization failed:", err)
				return
			}
		}
	})
}
