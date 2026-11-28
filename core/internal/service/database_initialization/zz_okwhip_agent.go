package database_initialization

import (
	"billionmail-core/internal/service/okwhip/agent"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Registered after rbac.go by the Go tool's lexical file initialization order:
// fresh databases need the original RBAC tables before UM role metadata.
func init() {
	registerHandler(func() {
		if agent.Enabled() {
			recordInitializationError("UM", initializeUM(context.Background(), g.DB()))
		}
	})
}
func initializeUM(ctx context.Context, db gdb.DB) error {
	if !agent.Enabled() {
		return nil
	}
	if err := agent.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return agent.ErrUnavailable
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return agent.InitializeTx(ctx, tx) })
}
