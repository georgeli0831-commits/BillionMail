package customerbatch

import "github.com/gogf/gf/v2/database/gdb"

// SyncAIStatsTx counts saved outcomes, not Run.Completed (which includes failed
// companies). A missing result table or inconsistent/missing run counters makes
// counts unknown; it never turns unprocessed/cancelled companies into failures.
// MODEL_OUTPUT_PARTIAL is an accepted partial research outcome, not a wholly
// failed company. No-usable findings remain unknown. Results counts processed
// companies, including these categories; it is never a business-success count.
func SyncAIStatsTx(tx gdb.TX, runID string) error {
	runs, err := tx.GetOne(`SELECT to_regclass('okwhip_sourcing_ai_runs') AS present`)
	if err != nil {
		return err
	}
	if runs["present"].IsEmpty() {
		return nil
	}
	results, err := tx.GetOne(`SELECT to_regclass('okwhip_sourcing_ai_results') AS present`)
	if err != nil {
		return err
	}
	if results["present"].IsEmpty() {
		_, err := tx.Exec(`UPDATE okwhip_customer_batches b SET status=r.status,counts_known=FALSE FROM okwhip_sourcing_ai_runs r WHERE b.origin_kind='ai' AND b.origin_id=r.id AND (?='' OR r.id=?)`, runID, runID)
		return err
	}
	_, err = tx.Exec(`WITH outcomes AS (
 SELECT run_id,COUNT(*)::int AS processed,
 COUNT(*) FILTER (WHERE data->>'status'='failed' OR (data->>'status'='partial' AND COALESCE(data->>'error_code','') NOT IN ('','MODEL_OUTPUT_PARTIAL','MODEL_NO_USABLE_FINDINGS')))::int AS failed,
 COUNT(*) FILTER (WHERE data->>'status'='unknown' OR (data->>'status'='partial' AND COALESCE(data->>'error_code','') IN ('','MODEL_NO_USABLE_FINDINGS')) OR NOT COALESCE(data->>'status' IN ('success','failed','partial','unknown','rules_only','already_complete','excluded','filtered_out'),FALSE))::int AS unknown,
 COUNT(*) FILTER (WHERE NOT COALESCE(data->>'status' IN ('success','failed','partial','unknown','rules_only','already_complete','excluded','filtered_out'),FALSE))::int AS invalid
 FROM okwhip_sourcing_ai_results WHERE (?='' OR run_id=?) GROUP BY run_id
 ), runs AS (
 SELECT id,status,
 CASE WHEN jsonb_typeof(data->'total')='number' AND data->>'total' ~ '^[0-9]{1,9}$' THEN (data->>'total')::int END AS total,
 CASE WHEN jsonb_typeof(data->'completed')='number' AND data->>'completed' ~ '^[0-9]{1,9}$' THEN (data->>'completed')::int END AS completed
 FROM okwhip_sourcing_ai_runs WHERE (?='' OR id=?)
 ) UPDATE okwhip_customer_batches b SET status=r.status,
 result_count=COALESCE(o.processed,0),failed_count=COALESCE(o.failed,0),unknown_count=COALESCE(o.unknown,0),
 unprocessed_count=CASE WHEN r.total IS NULL THEN b.unprocessed_count WHEN r.status='cancelled' THEN 0 ELSE greatest(0,r.total-COALESCE(o.processed,0)) END,
 cancelled_count=CASE WHEN r.total IS NULL THEN b.cancelled_count WHEN r.status='cancelled' THEN greatest(0,r.total-COALESCE(o.processed,0)) ELSE 0 END,
 counts_known=b.counts_known AND r.total IS NOT NULL AND r.completed IS NOT NULL AND r.completed=COALESCE(o.processed,0) AND COALESCE(o.processed,0)<=r.total AND COALESCE(o.invalid,0)=0
 FROM runs r LEFT JOIN outcomes o ON o.run_id=r.id WHERE b.origin_kind='ai' AND b.origin_id=r.id`, runID, runID, runID, runID)
	return err
}
