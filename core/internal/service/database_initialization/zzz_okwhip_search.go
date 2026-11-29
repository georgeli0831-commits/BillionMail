package database_initialization

import (
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if sourcingsearch.Enabled() {
			recordInitializationError("U3b", initializeSourcingSearch(context.Background(), g.DB()))
		}
	})
}
func initializeSourcingSearch(ctx context.Context, db gdb.DB) error {
	if !sourcingsearch.Enabled() {
		return nil
	}
	if err := sourcingsearch.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing search database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, statement := range append(sourcingsearch.SchemaStatements(), sourcingsearch.DiscoverySchemaStatements()...) {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
