package database_initialization

import (
	"billionmail-core/internal/service/okwhip/sourcingai"
	"context"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if sourcingai.Enabled() {
			recordInitializationError("U5", initializeSourcingAI(context.Background(), g.DB()))
		}
	})
}
func initializeSourcingAI(ctx context.Context, db gdb.DB) error {
	if !sourcingai.Enabled() {
		return nil
	}
	if err := sourcingai.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing AI research database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range sourcingai.SchemaStatements() {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
