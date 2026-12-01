package customeraudit

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const (
	pairBatchDefault = 200
	maxMembers       = 50
	maxRunsPerAdmin  = 1000
)

// Batch sizes are variables only so tests can force several cursor pages.
var (
	scanBatch = 500
	pairBatch = pairBatchDefault
)

var (
	ErrNotFound    = errors.New("审查记录不存在")
	ErrBusy        = errors.New("已有一个审查任务正在进行，请先完成或取消")
	ErrIdempotency = errors.New("同一幂等键已用于不同的请求")
	ErrStale       = errors.New("记录在审查后已被修改或已归档，请重新审查")
	ErrRefused     = errors.New("该操作不符合清理规则")
	ErrPolicy      = errors.New("审查规则版本已更新，请重新审查")
	idemPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`)
)

type Store struct {
	DB  gdb.DB
	now func() int64
}

func NewStore(db gdb.DB) *Store {
	return &Store{DB: db, now: func() int64 { return time.Now().Unix() }}
}

type kindSnapshot struct {
	MaxID         int64  `json:"max_id"`
	Total         int64  `json:"total"`
	Applicable    bool   `json:"applicable"`
	SkippedReason string `json:"skipped_reason,omitempty"`
}

type runCursor struct {
	KindIndex int    `json:"kind_index"`
	LastID    int64  `json:"last_id"`
	PairPrio  int    `json:"pair_prio"`
	PairType  string `json:"pair_type"`
	PairValue string `json:"pair_value"`
	PairKind  string `json:"pair_kind"`
}

// Run is the public view of one audit run with real counters.
type Run struct {
	ID              int64                   `json:"id"`
	Version         int                     `json:"version"`
	PolicyVersion   string                  `json:"policy_version"`
	Scope           Scope                   `json:"scope"`
	Full            bool                    `json:"full"`
	Snapshot        map[string]kindSnapshot `json:"snapshot"`
	State           string                  `json:"state"`
	Total           int64                   `json:"total"`
	Processed       int64                   `json:"processed"`
	SkippedArchived int64                   `json:"skipped_archived"`
	Duplicates      int64                   `json:"duplicates"`
	Conflicts       int64                   `json:"conflicts"`
	Reviews         int64                   `json:"reviews"`
	Failures        int64                   `json:"failures"`
	AICalls         int64                   `json:"ai_calls"`
	AIFailures      int64                   `json:"ai_failures"`
	AIInputTokens   int64                   `json:"ai_input_tokens"`
	AIOutputTokens  int64                   `json:"ai_output_tokens"`
	Error           string                  `json:"error"`
	CreatedBy       int64                   `json:"created_by"`
	CreatedAt       int64                   `json:"created_at"`
	UpdatedAt       int64                   `json:"updated_at"`
	CompletedAt     int64                   `json:"completed_at"`
}

func runFromRow(row gdb.Record) Run {
	r := Run{ID: row["id"].Int64(), Version: row["version"].Int(), PolicyVersion: row["policy_version"].String(), State: row["state"].String(),
		Total: row["total"].Int64(), Processed: row["processed"].Int64(), SkippedArchived: row["skipped_archived"].Int64(), Duplicates: row["duplicates"].Int64(),
		Conflicts: row["conflicts"].Int64(), Reviews: row["reviews"].Int64(), Failures: row["failures"].Int64(), AICalls: row["ai_calls"].Int64(),
		AIFailures: row["ai_failures"].Int64(), AIInputTokens: row["ai_input_tokens"].Int64(), AIOutputTokens: row["ai_output_tokens"].Int64(),
		Error: row["error"].String(), CreatedBy: row["created_by"].Int64(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64(),
		CompletedAt: row["completed_at"].Int64()}
	_ = json.Unmarshal(row["scope"].Bytes(), &r.Scope)
	_ = json.Unmarshal(row["snapshot"].Bytes(), &r.Snapshot)
	r.Full = r.Scope.Full()
	return r
}

// CreateRun freezes the snapshot: for each kind the current max id and the
// real number of rows in scope. Only one run scans at a time.
func (s *Store) CreateRun(ctx context.Context, actor int64, scope Scope, key string) (Run, error) {
	scope, err := scope.normalized()
	if err != nil || actor <= 0 || !idemPattern.MatchString(key) {
		return Run{}, ErrInvalid
	}
	var out Run
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, runLockID); err != nil {
			return err
		}
		if scope.ImportBatchID > 0 {
			members, err := tx.GetValue(`SELECT to_regclass('okwhip_sourcing_import_members') IS NOT NULL`)
			if err != nil {
				return err
			}
			scope.ImportMembers = members.Bool()
		}
		if row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_runs WHERE created_by=? AND idempotency_key=?`, actor, key); err != nil {
			return err
		} else if !row.IsEmpty() {
			out = runFromRow(row)
			wanted, _ := json.Marshal(scope)
			if canonicalJSON(row["scope"].Bytes()) != canonicalJSON(wanted) {
				return ErrIdempotency
			}
			return nil
		}
		if busy, err := tx.GetValue(`SELECT count(*) FROM okwhip_customer_audit_runs WHERE state IN ('scanning','pairing')`); err != nil {
			return err
		} else if busy.Int() > 0 {
			return ErrBusy
		}
		snapshot, total := map[string]kindSnapshot{}, int64(0)
		for _, kind := range scope.Kinds {
			where, args, ok := filter(kind, scope)
			if !ok {
				snapshot[kind] = kindSnapshot{SkippedReason: "filter_not_applicable"}
				continue
			}
			def := kindDefs[kind]
			if exists, err := tx.GetValue(`SELECT to_regclass(?) IS NOT NULL`, def.table); err != nil {
				return err
			} else if !exists.Bool() {
				snapshot[kind] = kindSnapshot{SkippedReason: "module_not_initialized"}
				continue
			}
			maxID, err := tx.GetValue(`SELECT COALESCE(max(id),0) FROM ` + def.table)
			if err != nil {
				return err
			}
			count, err := tx.GetValue(`SELECT count(*) FROM `+def.table+` WHERE id<=? AND `+where, append([]interface{}{maxID.Int64()}, args...)...)
			if err != nil {
				return err
			}
			snapshot[kind] = kindSnapshot{MaxID: maxID.Int64(), Total: count.Int64(), Applicable: true}
			total += count.Int64()
		}
		scopeJSON, _ := json.Marshal(scope)
		snapJSON, _ := json.Marshal(snapshot)
		cursorJSON, _ := json.Marshal(runCursor{})
		now := s.now()
		row, err := tx.GetOne(`INSERT INTO okwhip_customer_audit_runs(policy_version,scope,snapshot,cursor,state,total,created_by,idempotency_key,created_at,updated_at)
 VALUES(?,?,?,?,'scanning',?,?,?,?,?) RETURNING *`, PolicyVersion, string(scopeJSON), string(snapJSON), string(cursorJSON), total, actor, key, now, now)
		if err != nil {
			return err
		}
		out = runFromRow(row)
		return s.log(tx, "run_create", actor, out.ID, map[string]interface{}{"scope": scope, "total": total})
	})
	return out, err
}

const runLockID int64 = 0x4f4b43415544 // "OKCAUD"

func (s *Store) log(tx gdb.TX, action string, actor, subject int64, detail interface{}) error {
	raw, _ := json.Marshal(detail)
	_, err := tx.Exec(`INSERT INTO okwhip_customer_audit_log(action,actor_id,subject_id,detail,created_at) VALUES(?,?,?,?,?)`, action, actor, subject, string(raw), s.now())
	return err
}

func (s *Store) GetRun(ctx context.Context, id int64) (Run, error) {
	row, err := s.DB.GetOne(ctx, `SELECT * FROM okwhip_customer_audit_runs WHERE id=?`, id)
	if err != nil {
		return Run{}, err
	}
	if row.IsEmpty() {
		return Run{}, ErrNotFound
	}
	return runFromRow(row), nil
}

func (s *Store) Runs(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_customer_audit_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	out := []Run{}
	for _, row := range rows {
		out = append(out, runFromRow(row))
	}
	return out, nil
}

// Cancel stops a scanning/pairing run. Findings already made stay listed.
func (s *Store) Cancel(ctx context.Context, actor, id int64) (Run, error) {
	var out Run
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_runs WHERE id=? FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrNotFound
		}
		if oneOf(row["state"].String(), "scanning", "pairing") {
			row, err = tx.GetOne(`UPDATE okwhip_customer_audit_runs SET state='cancelled',version=version+1,updated_at=? WHERE id=? RETURNING *`, s.now(), id)
			if err != nil {
				return err
			}
			if err := s.log(tx, "run_cancel", actor, id, map[string]interface{}{}); err != nil {
				return err
			}
		}
		out = runFromRow(row)
		return nil
	})
	return out, err
}

// Step advances one batch: a scan page of the current kind, or a page of key
// groups during pairing. Callers repeat until the state is final.
func (s *Store) Step(ctx context.Context, actor, id int64) (Run, error) {
	var out Run
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_runs WHERE id=? FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrNotFound
		}
		run := runFromRow(row)
		var cursor runCursor
		_ = json.Unmarshal(row["cursor"].Bytes(), &cursor)
		switch run.State {
		case "scanning":
			err = s.scanStep(tx, &run, &cursor)
		case "pairing":
			err = s.pairStep(tx, &run, &cursor)
		default:
			out = run
			return nil
		}
		if err != nil {
			return err
		}
		cursorJSON, _ := json.Marshal(cursor)
		completed := int64(0)
		if run.State == "completed" {
			completed = s.now()
		}
		row, err = tx.GetOne(`UPDATE okwhip_customer_audit_runs SET state=?,cursor=?,processed=?,skipped_archived=?,duplicates=?,conflicts=?,reviews=?,failures=?,
 version=version+1,updated_at=?,completed_at=? WHERE id=? RETURNING *`, run.State, string(cursorJSON), run.Processed, run.SkippedArchived, run.Duplicates,
			run.Conflicts, run.Reviews, run.Failures, s.now(), completed, id)
		if err != nil {
			return err
		}
		out = runFromRow(row)
		return nil
	})
	return out, err
}

func (s *Store) scanStep(tx gdb.TX, run *Run, cursor *runCursor) error {
	for cursor.KindIndex < len(run.Scope.Kinds) {
		kind := run.Scope.Kinds[cursor.KindIndex]
		snap := run.Snapshot[kind]
		if !snap.Applicable || cursor.LastID >= snap.MaxID {
			cursor.KindIndex, cursor.LastID = cursor.KindIndex+1, 0
			continue
		}
		where, args, _ := filter(kind, run.Scope)
		def := kindDefs[kind]
		rows, err := tx.GetAll(`SELECT `+def.columns+`, EXISTS(SELECT 1 FROM okwhip_customer_audit_archive a WHERE a.kind=? AND a.entity_id=t.id AND a.active) AS archived
 FROM `+def.table+` t WHERE id>? AND id<=? AND `+where+` ORDER BY id LIMIT ?`,
			append(append([]interface{}{kind, cursor.LastID, snap.MaxID}, args...), scanBatch)...)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			cursor.KindIndex, cursor.LastID = cursor.KindIndex+1, 0
			continue
		}
		for _, row := range rows {
			cursor.LastID = row["id"].Int64()
			run.Processed++
			if row["archived"].Bool() {
				run.SkippedArchived++
				continue
			}
			e := toEntity(kind, row)
			if e.Fingerprint == "" {
				run.Failures++
				continue
			}
			summary, _ := json.Marshal(e.Summary)
			if _, err := tx.Exec(`INSERT INTO okwhip_customer_audit_entities(run_id,kind,entity_id,fingerprint,summary) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`,
				run.ID, kind, e.ID, e.Fingerprint, string(summary)); err != nil {
				return err
			}
			for _, key := range e.Keys {
				if _, err := tx.Exec(`INSERT INTO okwhip_customer_audit_keys(run_id,key_type,key_value,kind,entity_id) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`,
					run.ID, key.Type, key.Value, kind, e.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}
	run.State = "pairing"
	*cursor = runCursor{PairPrio: -1}
	return nil
}

const prioSQL = `CASE WHEN key_type IN ('company_exact','company_contact_exact','contact_exact') THEN 0 WHEN key_type='company_identity' THEN 1 ELSE 2 END`

// Member is one record inside a finding, frozen at scan time.
type Member struct {
	ID          int64                  `json:"id"`
	Fingerprint string                 `json:"fingerprint"`
	Summary     map[string]interface{} `json:"summary"`
}

func (s *Store) pairStep(tx gdb.TX, run *Run, cursor *runCursor) error {
	groups, err := tx.GetAll(`SELECT prio,key_type,key_value,kind,ids FROM (
 SELECT `+prioSQL+` AS prio,key_type,key_value,kind,array_agg(entity_id ORDER BY entity_id) AS ids,count(*) AS n
 FROM okwhip_customer_audit_keys WHERE run_id=? GROUP BY key_type,key_value,kind) g
 WHERE n>1 AND (prio,key_type,key_value,kind) > (?,?,?,?) ORDER BY prio,key_type,key_value,kind LIMIT ?`,
		run.ID, cursor.PairPrio, cursor.PairType, cursor.PairValue, cursor.PairKind, pairBatch)
	if err != nil {
		return err
	}
	if len(groups) == 0 {
		run.State = "completed"
		return nil
	}
	for _, group := range groups {
		cursor.PairPrio, cursor.PairType, cursor.PairValue, cursor.PairKind = group["prio"].Int(), group["key_type"].String(), group["key_value"].String(), group["kind"].String()
		ids := group["ids"].Int64s()
		if len(ids) == 0 {
			ids = parseIntArray(group["ids"].String())
		}
		if err := s.makeFinding(tx, run, cursor.PairType, cursor.PairValue, cursor.PairKind, ids); err != nil {
			return err
		}
	}
	return nil
}

func parseIntArray(raw string) []int64 {
	raw = strings.Trim(raw, "{}")
	out := []int64{}
	for _, part := range strings.Split(raw, ",") {
		var v int64
		for _, r := range strings.TrimSpace(part) {
			if r < '0' || r > '9' {
				v = -1
				break
			}
			v = v*10 + int64(r-'0')
		}
		if v > 0 {
			out = append(out, v)
		}
	}
	return out
}

func (s *Store) loadMembers(tx gdb.TX, runID int64, kind string, ids []int64) ([]Member, error) {
	rows, err := tx.GetAll(`SELECT entity_id,fingerprint,summary FROM okwhip_customer_audit_entities WHERE run_id=? AND kind=? AND entity_id IN(?) ORDER BY entity_id`, runID, kind, ids)
	if err != nil {
		return nil, err
	}
	members := []Member{}
	for _, row := range rows {
		m := Member{ID: row["entity_id"].Int64(), Fingerprint: row["fingerprint"].String(), Summary: map[string]interface{}{}}
		_ = json.Unmarshal(row["summary"].Bytes(), &m.Summary)
		members = append(members, m)
	}
	return members, nil
}

func memberSig(members []Member) string {
	ids := []string{}
	for _, m := range members {
		ids = append(ids, itoa(m.ID))
	}
	return strings.Join(ids, ",")
}

func (s *Store) makeFinding(tx gdb.TX, run *Run, keyType, keyValue, kind string, ids []int64) error {
	truncated := len(ids) > maxMembers
	if truncated {
		ids = ids[:maxMembers]
	}
	members, err := s.loadMembers(tx, run.ID, kind, ids)
	if err != nil || len(members) < 2 {
		return err
	}
	// The same member set is reported once, by its strongest key.
	if exists, err := tx.GetValue(`SELECT count(*) FROM okwhip_customer_audit_findings WHERE run_id=? AND kind=? AND members->>'sig'=?`, run.ID, kind, memberSig(members)); err != nil {
		return err
	} else if exists.Int() > 0 {
		return nil
	}
	class, reasons, err := s.classify(tx, run.ID, keyType, kind, members)
	if err != nil || class == "" {
		return err
	}
	switch class {
	case "exact":
		run.Duplicates += int64(len(members) - 1)
	case "conflict":
		run.Conflicts++
	default:
		run.Reviews++
	}
	payload, _ := json.Marshal(map[string]interface{}{"sig": memberSig(members), "items": members})
	reasonJSON, _ := json.Marshal(reasons)
	now := s.now()
	_, err = tx.Exec(`INSERT INTO okwhip_customer_audit_findings(run_id,policy_version,kind,class,key_type,key_value,members,reasons,truncated,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, run.ID, PolicyVersion, kind, class, keyType, keyValue, string(payload), string(reasonJSON), truncated, now, now)
	return err
}

// classify decides exact (auto-eligible), conflict or review. Only complete
// canonical copies under the same strategy with no dependent history and an
// identical do-not-contact position are exact.
func (s *Store) classify(tx gdb.TX, runID int64, keyType, kind string, members []Member) (string, []string, error) {
	switch keyType {
	case "company_exact":
		reasons, err := companyBlockers(tx, members)
		if err != nil {
			return "", nil, err
		}
		if len(reasons) > 0 {
			return "review", append([]string{"exact_copy_with_dependents"}, reasons...), nil
		}
		return "exact", []string{"complete_canonical_copy_same_strategy"}, nil
	case "company_contact_exact":
		if n, err := countRefs(tx, `SELECT count(*) FROM okwhip_sourcing_prospects WHERE contact_id IN(?)`, idsAfterFirst(members)); err != nil || n > 0 {
			return "review", []string{"exact_copy_with_dependents", "referenced_by_prospect"}, err
		}
		return "exact", []string{"complete_canonical_copy_same_company"}, nil
	case "contact_exact":
		if n, err := countRefs(tx, `SELECT count(*) FROM okwhip_sourcing_prospects WHERE original_contact_id IN(?)`, idsAfterFirst(members)); err != nil || n > 0 {
			return "review", []string{"exact_copy_with_dependents", "referenced_by_prospect"}, err
		}
		return "exact", []string{"complete_canonical_copy_same_group"}, nil
	case "company_identity":
		exactKeys, err := tx.GetAll(`SELECT DISTINCT key_value FROM okwhip_customer_audit_keys WHERE run_id=? AND kind=? AND key_type='company_exact' AND entity_id IN(?)`, runID, kind, memberIDs(members))
		if err != nil {
			return "", nil, err
		}
		if len(exactKeys) <= 1 {
			return "", nil, nil // identical copies are reported by company_exact
		}
		return "conflict", append([]string{"same_strategy_name_domain_different_fields"}, differingFields(members)...), nil
	case "company_contact_email":
		if distinct(members, "company_id") == 1 {
			return "conflict", []string{"same_company_email_different_fields"}, nil
		}
		return "review", []string{"shared_email_across_companies"}, nil
	case "contact_email":
		if distinct(members, "group_id") > 1 {
			return "review", []string{"same_email_in_different_groups_never_auto"}, nil
		}
		return "conflict", []string{"same_group_email_different_fields"}, nil
	case "whatsapp_phone", "whatsapp_user":
		reasons := []string{"shared_" + strings.TrimPrefix(keyType, "whatsapp_")}
		if distinct(members, "account_ref") > 1 {
			reasons = append(reasons, "different_whatsapp_accounts_never_merged")
		}
		return "review", reasons, nil
	case "prospect_email":
		return "review", []string{"shared_email_across_prospects"}, nil
	case "company_domain":
		return "review", []string{"same_domain"}, nil
	case "company_name_state":
		return "review", []string{"same_name_and_location"}, nil
	case "company_name_stem":
		return "review", []string{"similar_name"}, nil
	}
	return "", nil, nil
}

func memberIDs(members []Member) []int64 {
	ids := []int64{}
	for _, m := range members {
		ids = append(ids, m.ID)
	}
	return ids
}

func idsAfterFirst(members []Member) []int64 { return memberIDs(members)[1:] }

func countRefs(tx gdb.TX, query string, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	v, err := tx.GetValue(query, ids)
	return v.Int(), err
}

func distinct(members []Member, field string) int {
	seen := map[string]bool{}
	for _, m := range members {
		seen[strings.ToLower(jsonString(m.Summary[field]))] = true
	}
	return len(seen)
}

func jsonString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func differingFields(members []Member) []string {
	out := []string{}
	for _, field := range []string{"name", "country", "state", "entity_role", "status", "strategy_version"} {
		if distinct(members, field) > 1 {
			out = append(out, "differs:"+field)
		}
	}
	if len(out) == 0 {
		out = append(out, "differs:data")
	}
	sort.Strings(out)
	return out
}

// companyBlockers lists why non-canonical copies cannot be archived
// automatically: history that points at them or a different contact set.
func companyBlockers(tx gdb.TX, members []Member) ([]string, error) {
	others := idsAfterFirst(members)
	reasons := []string{}
	for _, m := range members[1:] {
		if jsonString(m.Summary["prospect_id"]) != "0" {
			reasons = append(reasons, "has_prospect")
			break
		}
	}
	for _, check := range []struct{ reason, query string }{
		{"has_prospect", `SELECT count(*) FROM okwhip_sourcing_prospects WHERE company_id IN(?)`},
		{"has_whatsapp_identity", `SELECT count(*) FROM okwhip_whatsapp_identities WHERE company_id IN(?)`},
	} {
		n, err := countRefs(tx, check.query, others)
		if err != nil {
			return nil, err
		}
		if n > 0 && !containsString(reasons, check.reason) {
			reasons = append(reasons, check.reason)
		}
	}
	sets := map[int64]string{}
	rows, err := tx.GetAll(`SELECT company_id, string_agg(lower(trim(email)), ',' ORDER BY lower(trim(email))) AS emails FROM okwhip_sourcing_contacts WHERE company_id IN(?) GROUP BY company_id`, memberIDs(members))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		sets[row["company_id"].Int64()] = row["emails"].String()
	}
	for _, id := range others {
		if sets[id] != sets[members[0].ID] {
			reasons = append(reasons, "contacts_differ")
			break
		}
	}
	return reasons, nil
}

func containsString(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}
