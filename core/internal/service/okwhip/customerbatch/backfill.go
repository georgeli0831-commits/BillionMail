package customerbatch

import (
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

// Sources are fixed server SQL, never caller-controlled identifiers. Queries
// read only existing task metadata; ephemeral provider payloads have no source.
var historicalSources = []struct{ table, query string }{
	{"okwhip_sourcing_imports", `SELECT 'import' AS kind,id::text AS origin,CASE WHEN source_kind='customs' THEN 'customs' ELSE 'other_import' END AS family,source_kind AS provider,'' AS model,source_name,strategy_id,'import' AS operation,'completed' AS status,created_at FROM okwhip_sourcing_imports`},
	{"okwhip_sourcing_search_runs", `SELECT 'local_filter' AS kind,id AS origin,'search_engine' AS family,'imported_pool' AS provider,'' AS model,'' AS source_name,strategy_id,'local_filter' AS operation,data->>'status' AS status,created_at FROM okwhip_sourcing_search_runs`},
	{"okwhip_sourcing_discovery_runs", `SELECT 'discovery' AS kind,id AS origin,'search_engine' AS family,data->>'provider' AS provider,'' AS model,'' AS source_name,(data->'input'->>'strategy_id')::bigint AS strategy_id,'discovery' AS operation,status,created_at FROM okwhip_sourcing_discovery_runs`},
	{"okwhip_sourcing_ai_runs", `SELECT 'ai' AS kind,id AS origin,'ai' AS family,data->>'supplier_name' AS provider,data->>'model_id' AS model,'' AS source_name,(data->>'strategy_id')::bigint AS strategy_id,data->>'mode' AS operation,status,created_at FROM okwhip_sourcing_ai_runs`},
	{"okwhip_sourcing_companies", `SELECT 'manual' AS kind,id::text AS origin,'manual' AS family,'' AS provider,'' AS model,'' AS source_name,strategy_id,'company_create' AS operation,'completed' AS status,created_at FROM okwhip_sourcing_companies WHERE import_batch_id=0`},
}

// BackfillTx is a startup migration; reads and refreshes never create batches.
// Original timestamps/IDs/statuses stay unchanged. Existing origins are skipped.
func BackfillTx(tx gdb.TX) error {
	queries := []string{}
	for _, source := range historicalSources {
		r, err := tx.GetOne(`SELECT to_regclass(?) AS present`, source.table)
		if err != nil {
			return err
		}
		if !r["present"].IsEmpty() {
			queries = append(queries, source.query)
		}
	}
	if len(queries) == 0 {
		return nil
	}
	query := queries[0]
	for _, q := range queries[1:] {
		query += " UNION ALL " + q
	}
	rows, err := tx.GetAll(`SELECT h.* FROM (` + query + `) h WHERE NOT EXISTS(SELECT 1 FROM okwhip_customer_batches b WHERE b.origin_kind=h.kind AND b.origin_id=h.origin) ORDER BY created_at,kind,origin`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		_, err := RegisterTx(tx, Input{Legacy: true, Family: r["family"].String(), Provider: r["provider"].String(), Model: r["model"].String(), Operation: r["operation"].String(), OriginKind: r["kind"].String(), OriginID: r["origin"].String(), SourceName: r["source_name"].String(), StrategyID: r["strategy_id"].Int64(), Status: r["status"].String(), StorageMode: "stored", CreatedAt: r["created_at"].Int64()})
		if err != nil {
			return fmt.Errorf("batch backfill: %w", err)
		}
	}
	return SyncTx(tx)
}

// SyncTx mirrors authoritative task status/counts without copying any results.
// It covers cancellation/worker-lease expiry paths as well as normal completion.
func SyncTx(tx gdb.TX) error {
	items := []struct{ table, sql string }{
		{"okwhip_sourcing_ai_runs", `UPDATE okwhip_customer_batches b SET status=r.status,result_count=COALESCE((r.data->>'completed')::int,0),failed_count=CASE WHEN r.status IN ('failed','partial','interrupted') THEN greatest(0,COALESCE((r.data->>'total')::int,0)-COALESCE((r.data->>'completed')::int,0)) ELSE 0 END FROM okwhip_sourcing_ai_runs r WHERE b.origin_kind='ai' AND b.origin_id=r.id`},
		{"okwhip_sourcing_discovery_runs", `UPDATE okwhip_customer_batches b SET status=r.status,result_count=COALESCE(jsonb_array_length(r.data->'results'),0),failed_count=CASE WHEN r.status IN ('failed','interrupted') THEN 1 ELSE 0 END FROM okwhip_sourcing_discovery_runs r WHERE b.origin_kind='discovery' AND b.origin_id=r.id`},
		{"okwhip_sourcing_search_runs", `UPDATE okwhip_customer_batches b SET status=r.data->>'status',result_count=COALESCE((r.data->'counts'->>'matched')::int,0),review_count=COALESCE((r.data->'counts'->>'unknown')::int,0) FROM okwhip_sourcing_search_runs r WHERE b.origin_kind='local_filter' AND b.origin_id=r.id`},
	}
	for _, item := range items {
		r, err := tx.GetOne(`SELECT to_regclass(?) AS present`, item.table)
		if err != nil {
			return err
		}
		if !r["present"].IsEmpty() {
			if _, err := tx.Exec(item.sql); err != nil {
				return err
			}
		}
	}
	// A lost preview response is never re-requested. Only our metadata expires.
	_, err := tx.Exec(`UPDATE okwhip_customer_batches SET status='interrupted',failed_count=1,updated_at=? WHERE storage_mode='ephemeral' AND status IN ('running','reserved') AND created_at<?`, time.Now().Unix(), time.Now().Add(-2*time.Minute).Unix())
	return err
}
func Sync(ctx context.Context, db gdb.DB) error {
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return SyncTx(tx) })
}
