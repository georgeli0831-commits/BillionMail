package customeraudit

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/gogf/gf/v2/database/gdb"
)

// Finding is the public view of one candidate group.
type Finding struct {
	ID            int64                  `json:"id"`
	RunID         int64                  `json:"run_id"`
	Version       int                    `json:"version"`
	PolicyVersion string                 `json:"policy_version"`
	Kind          string                 `json:"kind"`
	Class         string                 `json:"class"`
	KeyType       string                 `json:"key_type"`
	Members       []Member               `json:"members"`
	Reasons       []string               `json:"reasons"`
	Truncated     bool                   `json:"truncated"`
	Status        string                 `json:"status"`
	AIStatus      string                 `json:"ai_status"`
	AISuggestion  map[string]interface{} `json:"ai_suggestion"`
	ActionID      int64                  `json:"action_id"`
	UpdatedAt     int64                  `json:"updated_at"`
	// Sources lists, per company member id, the import batches it came from.
	Sources map[int64][]ImportSource `json:"sources,omitempty"`
}

func findingFromRow(row gdb.Record) Finding {
	f := Finding{ID: row["id"].Int64(), RunID: row["run_id"].Int64(), Version: row["version"].Int(), PolicyVersion: row["policy_version"].String(),
		Kind: row["kind"].String(), Class: row["class"].String(), KeyType: row["key_type"].String(), Truncated: row["truncated"].Bool(),
		Status: row["status"].String(), AIStatus: row["ai_status"].String(), ActionID: row["action_id"].Int64(), UpdatedAt: row["updated_at"].Int64(),
		AISuggestion: map[string]interface{}{}}
	var payload struct {
		Items []Member `json:"items"`
	}
	_ = json.Unmarshal(row["members"].Bytes(), &payload)
	f.Members = payload.Items
	_ = json.Unmarshal(row["reasons"].Bytes(), &f.Reasons)
	_ = json.Unmarshal(row["ai_suggestion"].Bytes(), &f.AISuggestion)
	return f
}

type FindingQuery struct {
	RunID  int64
	Class  string
	Status string
	Kind   string
	Page   int
	Size   int
}

func (s *Store) Findings(ctx context.Context, q FindingQuery) ([]Finding, int, error) {
	if q.RunID <= 0 || (q.Class != "" && !oneOf(q.Class, "exact", "conflict", "review", "quality")) || (q.Status != "" && !oneOf(q.Status, "open", "archived", "linked", "dismissed", "stale")) ||
		(q.Kind != "" && !oneOf(q.Kind, AllKinds...)) {
		return nil, 0, ErrInvalid
	}
	if q.Size <= 0 || q.Size > 100 {
		q.Size = 20
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	where, args := []string{"run_id=?"}, []interface{}{q.RunID}
	// Fixed order: each placeholder is appended together with its value.
	for _, filter := range []struct{ column, value string }{{"class", q.Class}, {"status", q.Status}, {"kind", q.Kind}} {
		if filter.value != "" {
			where, args = append(where, filter.column+"=?"), append(args, filter.value)
		}
	}
	clause := strings.Join(where, " AND ")
	total, err := s.DB.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_findings WHERE `+clause, args...)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_customer_audit_findings WHERE `+clause+` ORDER BY CASE class WHEN 'exact' THEN 0 WHEN 'conflict' THEN 1 ELSE 2 END, id LIMIT ? OFFSET ?`,
		append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		return nil, 0, err
	}
	out := []Finding{}
	companyIDs := []int64{}
	for _, row := range rows {
		f := findingFromRow(row)
		if f.Kind == KindCompany {
			companyIDs = append(companyIDs, memberIDs(f.Members)...)
		}
		out = append(out, f)
	}
	sources, err := companySources(ctx, s.DB, companyIDs)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		if out[i].Kind != KindCompany {
			continue
		}
		for _, id := range memberIDs(out[i].Members) {
			if list := sources[id]; len(list) > 0 {
				if out[i].Sources == nil {
					out[i].Sources = map[int64][]ImportSource{}
				}
				out[i].Sources[id] = list
			}
		}
	}
	return out, total.Int(), nil
}

// Decision is one reviewer (or auto-clean) action on a finding.
type Decision struct {
	FindingID      int64   `json:"finding_id"`
	FindingVersion int     `json:"finding_version"`
	Decision       string  `json:"decision"` // archive | link | dismiss
	CanonicalID    int64   `json:"canonical_id"`
	ArchiveIDs     []int64 `json:"archive_ids"`
	IdempotencyKey string  `json:"idempotency_key"`
}

type ActionResult struct {
	ActionID  int64   `json:"action_id"`
	FindingID int64   `json:"finding_id"`
	Decision  string  `json:"decision"`
	State     string  `json:"state"`
	Archived  []int64 `json:"archived"`
	Replayed  bool    `json:"replayed"`
	// LaterChanged lists members edited after the action (undo leaves them as is).
	LaterChanged []int64 `json:"later_changed,omitempty"`
}

const findingLockNS int32 = 0x4f4b4341 // "OKCA"

func (d Decision) inputHash() string {
	ids := append([]int64{}, d.ArchiveIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	parts := []string{itoa(d.FindingID), itoa(int64(d.FindingVersion)), d.Decision, itoa(d.CanonicalID)}
	for _, id := range ids {
		parts = append(parts, itoa(id))
	}
	return hash(parts...)
}

// Decide applies archive, link or dismiss. The do-not-contact lock is taken
// first, then the finding, then each live member row; a member whose live
// fingerprint differs from the scanned one makes the finding stale.
func (s *Store) Decide(ctx context.Context, actor int64, d Decision) (ActionResult, error) {
	if actor <= 0 || d.FindingID <= 0 || len(d.ArchiveIDs) > maxMembers || !idemPattern.MatchString(d.IdempotencyKey) || !oneOf(d.Decision, "archive", "link", "dismiss") {
		return ActionResult{}, ErrInvalid
	}
	var out ActionResult
	stale := false
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppressionFirst(ctx, tx); err != nil {
			return err
		}
		if err := s.checkActor(tx, actor); err != nil {
			return err
		}
		if replay, ok, err := s.replay(tx, actor, d); err != nil || ok {
			out = replay
			return err
		}
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?,?)`, findingLockNS, int32(d.FindingID)); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_findings WHERE id=? FOR UPDATE`, d.FindingID)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrNotFound
		}
		f := findingFromRow(row)
		if f.PolicyVersion != PolicyVersion {
			return ErrPolicy
		}
		if f.Status != "open" || f.Version != d.FindingVersion {
			return ErrStale
		}
		if f.Class == "quality" && d.Decision != "dismiss" {
			return refused("数据质量问题只能在原模块修正后标记已处理，不能归档或合并")
		}
		ids := memberIDs(f.Members)
		archive := []int64{}
		if d.Decision != "dismiss" {
			if !containsID(ids, d.CanonicalID) {
				return ErrInvalid
			}
		}
		if d.Decision == "archive" {
			if f.Kind == KindWhatsApp {
				return refused("WhatsApp 身份属于不同账号的许可与会话，不做归档，只能标记同一实体")
			}
			for _, id := range d.ArchiveIDs {
				if id == d.CanonicalID || !containsID(ids, id) || containsID(archive, id) {
					return ErrInvalid
				}
				archive = append(archive, id)
			}
			if len(archive) == 0 {
				return ErrInvalid
			}
		}
		live, err := lockLive(tx, f.Kind, ids)
		if err != nil {
			return err
		}
		before := []map[string]interface{}{}
		for _, m := range f.Members {
			current, ok := live[m.ID]
			if !ok || current.Fingerprint != m.Fingerprint {
				stale = true
				return ErrStale
			}
			snapshot := map[string]interface{}{"id": m.ID, "fingerprint": m.Fingerprint, "summary": current.Summary}
			if email := normEmail(jsonString(current.Summary["email"])); email != "" && current.Summary["email"] != nil {
				snapshot["suppressed"] = suppressedTx(ctx, tx, email)
			}
			before = append(before, snapshot)
		}
		if n, err := tx.GetValue(`SELECT count(*) FROM okwhip_customer_audit_archive WHERE active AND kind=? AND entity_id IN(?)`, f.Kind, ids); err != nil {
			return err
		} else if n.Int() > 0 && d.Decision != "dismiss" {
			stale = true
			return ErrStale
		}
		if d.Decision == "archive" {
			if err := archiveAllowed(tx, f.Kind, live[d.CanonicalID], archive, live); err != nil {
				return err
			}
		}
		membersJSON, _ := json.Marshal(map[string]interface{}{"ids": ids, "archive": archive})
		beforeJSON, _ := json.Marshal(before)
		now := s.now()
		action, err := tx.GetOne(`INSERT INTO okwhip_customer_audit_actions(finding_id,policy_version,decision,kind,canonical_id,members,before,state,actor_id,idempotency_key,input_hash,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,'applied',?,?,?,?,?) RETURNING id`, f.ID, PolicyVersion, d.Decision, f.Kind, d.CanonicalID, string(membersJSON), string(beforeJSON), actor, d.IdempotencyKey, d.inputHash(), now, now)
		if err != nil {
			return err
		}
		actionID := action["id"].Int64()
		for _, id := range archive {
			if _, err := tx.Exec(`INSERT INTO okwhip_customer_audit_archive(kind,entity_id,canonical_id,action_id,created_at,updated_at) VALUES(?,?,?,?,?,?)`, f.Kind, id, d.CanonicalID, actionID, now, now); err != nil {
				return err
			}
		}
		status := map[string]string{"archive": "archived", "link": "linked", "dismiss": "dismissed"}[d.Decision]
		if _, err := tx.Exec(`UPDATE okwhip_customer_audit_findings SET status=?,version=version+1,decided_by=?,action_id=?,updated_at=? WHERE id=?`, status, actor, actionID, now, f.ID); err != nil {
			return err
		}
		out = ActionResult{ActionID: actionID, FindingID: f.ID, Decision: d.Decision, State: "applied", Archived: archive}
		return s.log(tx, "decide_"+d.Decision, actor, actionID, map[string]interface{}{"finding_id": f.ID, "canonical_id": d.CanonicalID, "archive": archive})
	})
	if stale && errors.Is(err, ErrStale) {
		_, _ = s.DB.Exec(ctx, `UPDATE okwhip_customer_audit_findings SET status='stale',version=version+1,updated_at=? WHERE id=? AND status='open'`, s.now(), d.FindingID)
	}
	return out, err
}

func refused(message string) error { return &RefusedError{message} }

// RefusedError carries a reviewer-facing reason for a rule refusal.
type RefusedError struct{ Message string }

func (e *RefusedError) Error() string        { return e.Message }
func (e *RefusedError) Is(target error) bool { return target == ErrRefused }

// suppressionFirst takes the do-not-contact lock before any audit lock so an
// opt-out and a clean-up never interleave (same order as BM1/U1 senders).
func suppressionFirst(ctx context.Context, tx gdb.TX) error {
	if !suppression.Enabled() {
		return nil
	}
	return suppression.AcquireTx(ctx, tx)
}

func suppressedTx(ctx context.Context, tx gdb.TX, email string) bool {
	if !suppression.Enabled() {
		return false
	}
	return suppression.IsSuppressed(suppression.CheckTx(ctx, tx, email))
}

func (s *Store) replay(tx gdb.TX, actor int64, d Decision) (ActionResult, bool, error) {
	row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_actions WHERE actor_id=? AND idempotency_key=?`, actor, d.IdempotencyKey)
	if err != nil || row.IsEmpty() {
		return ActionResult{}, false, err
	}
	if row["input_hash"].String() != d.inputHash() {
		return ActionResult{}, true, ErrIdempotency
	}
	var members struct {
		Archive []int64 `json:"archive"`
	}
	_ = json.Unmarshal(row["members"].Bytes(), &members)
	return ActionResult{ActionID: row["id"].Int64(), FindingID: row["finding_id"].Int64(), Decision: row["decision"].String(), State: row["state"].String(), Archived: members.Archive, Replayed: true}, true, nil
}

func containsID(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// lockLive reads and row-locks the members' current values.
func lockLive(tx gdb.TX, kind string, ids []int64) (map[int64]entity, error) {
	def := kindDefs[kind]
	columns, err := columnsFor(tx, kind)
	if err != nil {
		return nil, err
	}
	rows, err := tx.GetAll(`SELECT `+columns+` FROM `+def.table+` t WHERE id IN(?) ORDER BY id FOR UPDATE OF t`, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64]entity{}
	for _, row := range rows {
		e := toEntity(kind, row)
		out[e.ID] = e
	}
	return out, nil
}

// archiveAllowed re-checks the clean-up rules on live data for every archive,
// manual or automatic: no cross-group contacts, no history pointing at an
// archived copy, and an identical do-not-contact position.
func archiveAllowed(tx gdb.TX, kind string, canonical entity, archive []int64, live map[int64]entity) error {
	switch kind {
	case KindContact:
		for _, id := range archive {
			if jsonString(live[id].Summary["group_id"]) != jsonString(canonical.Summary["group_id"]) {
				return refused("不同分组里的同一邮箱是各自的订阅关系，不能归档，只能标记同一实体")
			}
			if jsonString(live[id].Summary["active"]) != jsonString(canonical.Summary["active"]) {
				return refused("订阅/退订状态不同，不能归档")
			}
		}
		if n, err := countRefs(tx, `SELECT count(*) FROM okwhip_sourcing_prospects WHERE original_contact_id IN(?)`, archive); err != nil || n > 0 {
			return orRefused(err, "该联系人被潜客记录引用，不能归档")
		}
	case KindCompanyContact:
		for _, id := range archive {
			if jsonString(live[id].Summary["company_id"]) != jsonString(canonical.Summary["company_id"]) {
				return refused("不同公司的联系人不能归档，只能标记同一实体")
			}
		}
		if n, err := countRefs(tx, `SELECT count(*) FROM okwhip_sourcing_prospects WHERE contact_id IN(?)`, archive); err != nil || n > 0 {
			return orRefused(err, "该联系人被潜客记录引用，不能归档")
		}
	case KindCompany:
		for _, id := range archive {
			if jsonString(live[id].Summary["prospect_id"]) != "0" {
				return refused("已转为潜客的公司不能归档，只能标记同一实体")
			}
		}
		for _, check := range []struct{ query, message string }{
			{`SELECT count(*) FROM okwhip_sourcing_prospects WHERE company_id IN(?)`, "已转为潜客的公司不能归档，只能标记同一实体"},
			{`SELECT count(*) FROM okwhip_whatsapp_identities WHERE company_id IN(?)`, "公司已关联 WhatsApp 身份，不能归档，只能标记同一实体"},
		} {
			if n, err := countRefs(tx, check.query, archive); err != nil || n > 0 {
				return orRefused(err, check.message)
			}
		}
	case KindProspect:
		return refused("潜客记录带有分组与发信历史，不做归档，只能标记同一实体")
	}
	return nil
}

func orRefused(err error, message string) error {
	if err != nil {
		return err
	}
	return refused(message)
}

// Undo reverses one action inside this module only. Original rows were never
// written, so later edits, opt-outs and consent changes stay exactly as they
// are; members changed since the action are reported, not reverted.
func (s *Store) Undo(ctx context.Context, actor, actionID int64, key string) (ActionResult, error) {
	if actor <= 0 || actionID <= 0 || !idemPattern.MatchString(key) {
		return ActionResult{}, ErrInvalid
	}
	var out ActionResult
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppressionFirst(ctx, tx); err != nil {
			return err
		}
		if err := s.checkActor(tx, actor); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_customer_audit_actions WHERE id=? FOR UPDATE`, actionID)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrNotFound
		}
		var members struct {
			IDs     []int64 `json:"ids"`
			Archive []int64 `json:"archive"`
		}
		_ = json.Unmarshal(row["members"].Bytes(), &members)
		out = ActionResult{ActionID: actionID, FindingID: row["finding_id"].Int64(), Decision: row["decision"].String(), State: "undone", Archived: members.Archive}
		if row["state"].String() == "undone" {
			if row["undo_actor_id"].Int64() == actor && row["undo_key"].String() == key {
				out.Replayed = true
				return nil
			}
			return ErrStale
		}
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?,?)`, findingLockNS, int32(out.FindingID)); err != nil {
			return err
		}
		var before []struct {
			ID          int64  `json:"id"`
			Fingerprint string `json:"fingerprint"`
		}
		_ = json.Unmarshal(row["before"].Bytes(), &before)
		live, err := lockLive(tx, row["kind"].String(), members.IDs)
		if err != nil {
			return err
		}
		for _, b := range before {
			if current, ok := live[b.ID]; !ok || current.Fingerprint != b.Fingerprint {
				out.LaterChanged = append(out.LaterChanged, b.ID)
			}
		}
		now := s.now()
		if _, err := tx.Exec(`UPDATE okwhip_customer_audit_archive SET active=FALSE,updated_at=? WHERE action_id=? AND active`, now, actionID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE okwhip_customer_audit_actions SET state='undone',undo_actor_id=?,undo_key=?,updated_at=? WHERE id=?`, actor, key, now, actionID); err != nil {
			return err
		}
		// Reopen the finding only if this action is still the one it records.
		if _, err := tx.Exec(`UPDATE okwhip_customer_audit_findings SET status='open',action_id=0,decided_by=0,version=version+1,updated_at=? WHERE id=? AND action_id=?`, now, out.FindingID, actionID); err != nil {
			return err
		}
		return s.log(tx, "undo", actor, actionID, map[string]interface{}{"later_changed": out.LaterChanged})
	})
	return out, err
}

type AutoCleanResult struct {
	Applied  int      `json:"applied"`
	Stale    int      `json:"stale"`
	Refused  int      `json:"refused"`
	Failed   int      `json:"failed"`
	Archived int      `json:"archived"`
	Errors   []string `json:"errors,omitempty"`
	// Remaining counts open exact findings still waiting; Done is true only
	// when none remain, never because a page limit was reached.
	Remaining int  `json:"remaining"`
	Done      bool `json:"done"`
}

// AutoClean archives the open exact findings of a completed run, one finding
// per transaction, keeping the lowest id as canonical. Each finding uses a
// deterministic idempotency key so a repeated call never acts twice.
func (s *Store) AutoClean(ctx context.Context, actor, runID int64, limit int) (AutoCleanResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if err := s.liveAdmin(ctx, actor); err != nil {
		return AutoCleanResult{}, err
	}
	run, err := s.GetRun(ctx, runID)
	if err != nil {
		return AutoCleanResult{}, err
	}
	if run.State != "completed" || run.PolicyVersion != PolicyVersion {
		return AutoCleanResult{}, ErrPolicy
	}
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_customer_audit_findings WHERE run_id=? AND class='exact' AND status='open' AND policy_version=? ORDER BY id LIMIT ?`, runID, PolicyVersion, limit)
	if err != nil {
		return AutoCleanResult{}, err
	}
	result := AutoCleanResult{}
	for _, row := range rows {
		f := findingFromRow(row)
		ids := memberIDs(f.Members)
		d := Decision{FindingID: f.ID, FindingVersion: f.Version, Decision: "archive", CanonicalID: ids[0], ArchiveIDs: ids[1:], IdempotencyKey: "auto-clean-finding-" + itoa(f.ID) + "-v" + itoa(int64(f.Version))}
		action, err := s.Decide(ctx, actor, d)
		switch {
		case err == nil:
			result.Applied++
			result.Archived += len(action.Archived)
		case errors.Is(err, ErrActor):
			// Revoked mid-way: stop; earlier findings stay applied and reported.
			return result, err
		case errors.Is(err, ErrStale):
			result.Stale++
		case errors.Is(err, ErrRefused):
			result.Refused++
			// A refused exact finding stays for manual review.
			_, _ = s.DB.Exec(ctx, `UPDATE okwhip_customer_audit_findings SET class='review',reasons=reasons||?::jsonb,version=version+1,updated_at=? WHERE id=? AND status='open'`, `["auto_refused"]`, s.now(), f.ID)
		default:
			result.Failed++
			if len(result.Errors) < 5 {
				result.Errors = append(result.Errors, err.Error())
			}
		}
	}
	remaining, err := s.DB.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_findings WHERE run_id=? AND class='exact' AND status='open' AND policy_version=?`, runID, PolicyVersion)
	if err != nil {
		return result, err
	}
	result.Remaining = remaining.Int()
	result.Done = result.Remaining == 0
	return result, nil
}
