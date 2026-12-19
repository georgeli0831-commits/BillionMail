package customerbatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"strings"
	"time"
	"unicode/utf8"
)

const ledgerLock int64 = 0x4f4b4241544348

// MaxQueryRunes is the existing Brave/UI bound shared by task metadata and MCP.
const MaxQueryRunes = 600

var ErrInvalid = errors.New("invalid customer batch metadata")
var singapore = time.FixedZone("Asia/Singapore", 8*60*60)

func validText(v string, n int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= n && !strings.ContainsAny(v, "\x00\r\n")
}
func validFamily(v string) bool {
	return v == "ai" || v == "search_engine" || v == "customs" || v == "other_import" || v == "manual"
}
func label(in Input) string {
	switch in.Family {
	case "ai":
		return "AI搜客"
	case "customs":
		return "海关导入"
	case "other_import":
		return "资料导入"
	case "manual":
		return "手动录入"
	}
	return map[string]string{"brave": "Brave", "serper": "Serper", "tavily": "Tavily", "exa": "Exa", "hunter": "Hunter", "imported_pool": "候选池筛选"}[in.Provider]
}

// RegisterTx runs inside the caller's creation transaction. It takes its lock
// after suppression/sourcing/task locks. A replay finds the origin before
// consuming a daily number. No external I/O happens while this lock is held.
func RegisterTx(tx gdb.TX, in Input) (Batch, error) {
	if !validFamily(in.Family) || in.OriginID == "" || in.OriginKind == "" || in.CreatedAt <= 0 || !validText(in.OriginID, 128) || !validText(in.OriginKind, 40) || !validText(in.Provider, 100) || !validText(in.Model, 200) || !validText(in.SourceName, 200) || !validText(in.Operation, 40) || !validText(in.Status, 24) || !validText(in.StorageMode, 24) || !validText(in.Parameters.Query, MaxQueryRunes) || !validText(in.Parameters.Domain, 253) || !validText(in.Parameters.Country, 100) || !validText(in.Parameters.SearchLang, 16) || !validText(in.Parameters.Mode, 24) || !validText(in.Parameters.TargetChannel, 24) {
		return Batch{}, ErrInvalid
	}
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, ledgerLock); err != nil {
		return Batch{}, err
	}
	prior, err := tx.GetOne(`SELECT * FROM okwhip_customer_batches WHERE origin_kind=? AND origin_id=?`, in.OriginKind, in.OriginID)
	if err != nil {
		return Batch{}, err
	}
	if !prior.IsEmpty() {
		return fromRow(prior)
	}
	day := time.Unix(in.CreatedAt, 0).In(singapore).Format("2006-01-02")
	seq, err := tx.GetOne(`INSERT INTO okwhip_customer_batch_days(id,sequence,created_at,updated_at) VALUES (?,1,?,?) ON CONFLICT(id) DO UPDATE SET sequence=okwhip_customer_batch_days.sequence+1,updated_at=EXCLUDED.updated_at RETURNING sequence`, day, in.CreatedAt, in.CreatedAt)
	if err != nil {
		return Batch{}, err
	}
	name := fmt.Sprintf("%s · %s · %03d", day, label(in), seq["sequence"].Int64())
	params, _ := json.Marshal(in.Parameters)
	row, err := tx.GetOne(`INSERT INTO okwhip_customer_batches(batch_date,daily_sequence,name,family,provider,model,operation,origin_kind,origin_id,source_name,strategy_id,status,storage_mode,parameters,counts_known,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,CAST(? AS JSONB),?,?,?) RETURNING *`, day, seq["sequence"].Int64(), name, in.Family, in.Provider, in.Model, in.Operation, in.OriginKind, in.OriginID, in.SourceName, in.StrategyID, in.Status, in.StorageMode, string(params), !in.Legacy, in.CreatedAt, in.CreatedAt)
	if err != nil {
		return Batch{}, err
	}
	return fromRow(row)
}

func UpdateTx(tx gdb.TX, kind, id, status string, c Counts) error {
	if !validText(status, 24) || c.New < 0 || c.Reused < 0 || c.Review < 0 || c.Conflict < 0 || c.Failed < 0 || c.Results < 0 || c.Unprocessed < 0 || c.Cancelled < 0 || c.Unknown < 0 {
		return ErrInvalid
	}
	_, err := tx.Exec(`UPDATE okwhip_customer_batches SET status=?,new_count=?,reused_count=?,review_count=?,conflict_count=?,failed_count=?,result_count=?,unprocessed_count=?,cancelled_count=?,unknown_count=?,updated_at=? WHERE origin_kind=? AND origin_id=?`, status, c.New, c.Reused, c.Review, c.Conflict, c.Failed, c.Results, c.Unprocessed, c.Cancelled, c.Unknown, time.Now().Unix(), kind, id)
	return err
}
func fromRow(r gdb.Record) (Batch, error) {
	b := Batch{CountsKnown: r["counts_known"].Bool(), ID: r["id"].Int64(), Date: r["batch_date"].String(), Sequence: r["daily_sequence"].Int64(), Name: r["name"].String(), Family: r["family"].String(), Provider: r["provider"].String(), Model: r["model"].String(), Operation: r["operation"].String(), OriginKind: r["origin_kind"].String(), OriginID: r["origin_id"].String(), SourceName: r["source_name"].String(), StrategyID: r["strategy_id"].Int64(), Status: r["status"].String(), StorageMode: r["storage_mode"].String(), CreatedAt: r["created_at"].Int64(), UpdatedAt: r["updated_at"].Int64(), Counts: Counts{Unprocessed: r["unprocessed_count"].Int(), Cancelled: r["cancelled_count"].Int(), Unknown: r["unknown_count"].Int(), New: r["new_count"].Int(), Reused: r["reused_count"].Int(), Review: r["review_count"].Int(), Conflict: r["conflict_count"].Int(), Failed: r["failed_count"].Int(), Results: r["result_count"].Int()}}
	err := json.Unmarshal(r["parameters"].Bytes(), &b.Parameters)
	return b, err
}
func List(ctx context.Context, db gdb.DB, in ListInput) (Page, error) {
	page := Page{List: []Batch{}}
	if db == nil || in.Limit < 1 || in.Limit > 50 || in.Offset < 0 || in.Offset > 1000000 || in.Family != "" && !validFamily(in.Family) || !validText(in.Provider, 100) || !validText(in.Status, 24) {
		return page, ErrInvalid
	}
	if (in.OriginKind == "") != (in.OriginID == "") || !validText(in.OriginKind, 40) || !validText(in.OriginID, 128) {
		return page, ErrInvalid
	}
	if in.Date != "" {
		if _, err := time.Parse("2006-01-02", in.Date); err != nil {
			return page, ErrInvalid
		}
	}
	where := ` WHERE (?='' OR batch_date=?) AND (?='' OR family=?) AND (?='' OR provider=?) AND (?='' OR status=?)`
	args := []any{in.Date, in.Date, in.Family, in.Family, in.Provider, in.Provider, in.Status, in.Status}
	if in.OriginID != "" {
		where += ` AND origin_kind=? AND origin_id=?`
		args = append(args, in.OriginKind, in.OriginID)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := Sync(ctx, db); err != nil {
		return page, err
	}
	rows, err := db.GetAll(ctx, `SELECT * FROM okwhip_customer_batches`+where+` ORDER BY batch_date DESC,daily_sequence DESC LIMIT ? OFFSET ?`, append(args, in.Limit, in.Offset)...)
	if err != nil {
		return page, err
	}
	for _, r := range rows {
		b, e := fromRow(r)
		if e != nil {
			return page, e
		}
		page.List = append(page.List, b)
	}
	page.Total, err = db.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_customer_batches`+where, args...)
	return page, err
}
