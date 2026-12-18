package database_initialization

import (
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func init() {
	registerHandler(func() {
		if sourcing.Enabled() {
			recordInitializationError("U3", initializeU3(context.Background(), g.DB()))
		}
	})
}

func initializeU3(ctx context.Context, db gdb.DB) error {
	if !sourcing.Enabled() {
		return nil
	}
	if err := sourcing.ValidateConfig(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing U3 database")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		statements := append(sourcing.SchemaStatements(), bulkmail.SchemaStatements()...)
		statements = append(statements, bulkmail.ConsentSchemaStatements()...)
		statements = append(statements, bulkmail.CampaignSchemaStatements()...)
		statements = append(statements, mailhealth.SchemaStatements()...)
		for _, statement := range statements {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	})
}
