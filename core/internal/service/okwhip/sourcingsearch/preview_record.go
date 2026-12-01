package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"regexp"
	"time"
)

var previewRequestID = regexp.MustCompile(`^[A-Za-z0-9:_-]{8,128}$`)
var ErrPreviewAttempted = errors.New("search request already attempted; temporary results cannot be replayed")

// RecordPreview records only our bounded task inputs and counts. It never
// serializes the preview, an error string, URL, title, snippet or contact. A
// repeated request is refused before paid I/O instead of replaying results.
func RecordPreview(ctx context.Context, db gdb.DB, origin string, input LocalProviderQuery, preview func(context.Context, LocalProviderQuery) (LocalSearchPreview, error)) (LocalSearchPreview, error) {
	if db == nil || !previewRequestID.MatchString(origin) {
		return LocalSearchPreview{}, customerbatch.ErrInvalid
	}
	provider, err := localProviderName([]string{input.Provider})
	if err != nil {
		return LocalSearchPreview{}, err
	}
	input.Provider = provider
	if err := validateLocalQuery(input); err != nil {
		return LocalSearchPreview{}, err
	}
	var batch customerbatch.Batch
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// RegisterTx's origin lock serializes repeat requests as well as dates.
		var err error
		batch, err = customerbatch.RegisterTx(tx, customerbatch.Input{Family: "search_engine", Provider: provider, Operation: "preview", OriginKind: "ui_preview", OriginID: origin, Status: "reserved", StorageMode: "ephemeral", Parameters: customerbatch.Parameters{Query: input.Query, Domain: input.Domain, Country: input.Country, SearchLang: input.SearchLang, TargetChannel: input.ContactChannel}, CreatedAt: time.Now().Unix()})
		if err != nil {
			return err
		}
		row, err := tx.GetOne(`UPDATE okwhip_customer_batches SET status='running' WHERE id=? AND status='reserved' RETURNING id`, batch.ID)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrPreviewAttempted
		}
		return nil
	})
	if err != nil {
		return LocalSearchPreview{}, err
	}
	result, callErr := preview(ctx, input)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	status := "completed"
	counts := customerbatch.Counts{Results: len(result.Results)}
	if callErr != nil || ctx.Err() != nil {
		status = "failed"
		counts = customerbatch.Counts{Failed: 1}
	}
	finishErr := db.Transaction(finishCtx, func(ctx context.Context, tx gdb.TX) error {
		return customerbatch.UpdateTx(tx, "ui_preview", origin, status, counts)
	})
	if callErr != nil {
		return LocalSearchPreview{}, callErr
	}
	if ctx.Err() != nil {
		return LocalSearchPreview{}, ctx.Err()
	}
	if finishErr != nil {
		return LocalSearchPreview{}, finishErr
	}
	result.BatchID = batch.ID
	result.BatchName = batch.Name
	return result, nil
}
