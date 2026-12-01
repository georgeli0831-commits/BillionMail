package customeraudit

// Synthetic fixtures only: an isolated local PostgreSQL schema and a local
// HTTP server standing in for the model. Nothing reaches a real provider.

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func fixture(t *testing.T) (*Store, gdb.DB) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("customer_audit_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	statements := []string{
		// Synthetic account tables: account 1 is an active admin, 2 an operator.
		`CREATE TABLE account (account_id BIGINT PRIMARY KEY, status INTEGER NOT NULL)`,
		`CREATE TABLE role (role_id BIGINT PRIMARY KEY, role_name TEXT NOT NULL, status INTEGER NOT NULL)`,
		`CREATE TABLE account_role (account_id BIGINT NOT NULL, role_id BIGINT NOT NULL)`,
		`INSERT INTO account VALUES (1,1),(2,1)`,
		`INSERT INTO role VALUES (1,'admin',1),(2,'operator',1)`,
		`INSERT INTO account_role VALUES (1,1),(2,2)`,
		`CREATE TABLE bm_contact_groups (id SERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE bm_contacts (id SERIAL PRIMARY KEY, email VARCHAR(320) NOT NULL, group_id INTEGER REFERENCES bm_contact_groups(id) ON DELETE SET NULL,
 active INTEGER DEFAULT 1, task_id INTEGER DEFAULT 0, create_time INTEGER NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()), status INTEGER DEFAULT 0,
 attribs JSONB DEFAULT '{}'::jsonb, last_active_at INTEGER DEFAULT 0, UNIQUE(group_id,email))`,
	}
	statements = append(statements, sourcing.SchemaStatements()...)
	statements = append(statements, whatsapp.SchemaStatements()...)
	statements = append(statements, suppression.SchemaStatements()...)
	for repeat := 0; repeat < 2; repeat++ {
		statements = append(statements, SchemaStatements()...)
	}
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	return NewStore(db), db
}

func exec(t *testing.T, db gdb.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(query, err)
	}
}

func company(t *testing.T, db gdb.DB, name, domain, data string) int64 {
	t.Helper()
	row, err := db.GetOne(context.Background(), `INSERT INTO okwhip_sourcing_companies(strategy_id,strategy_version,name,normalized_name,domain,country,state,entity_role,data,created_at,updated_at)
 VALUES(1,1,?,lower(?),?,'US','CA','buyer',?,100,100) RETURNING id`, name, name, domain, data)
	if err != nil {
		t.Fatal(err)
	}
	return row["id"].Int64()
}

func seed(t *testing.T, db gdb.DB) map[string]int64 {
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	ids := map[string]int64{}
	ids["a1"] = company(t, db, "Acme Bakery", "acme.example", `{"type":"bakery","note":"x"}`)
	ids["a2"] = company(t, db, "Acme Bakery", "acme.example", `{"note":"x","type":"bakery"}`) // same content, keys reordered
	ids["a3"] = company(t, db, "Acme Bakery", "acme.example", `{"type":"cafe"}`)
	ids["b1"] = company(t, db, "Blue Cafe", "shared.example", `{}`)
	ids["c1"] = company(t, db, "Cedar Foods", "shared.example", `{}`)
	ids["d1"] = company(t, db, "Delta Dairy", "delta.example", `{}`)
	ids["d2"] = company(t, db, "Delta Dairy", "delta.example", `{}`)
	exec(t, db, `INSERT INTO okwhip_whatsapp_identities(company_id,account_ref,user_id,phone,display_name,created_at,updated_at) VALUES(?,'acct-1','US.u1','+15550000001','D',1,1),(?,'acct-2','US.u2','+15550000001','B',1,1)`, ids["d2"], ids["b1"])
	exec(t, db, `INSERT INTO bm_contact_groups(id,name) VALUES(1,'g1'),(2,'g2')`)
	exec(t, db, `INSERT INTO bm_contacts(email,group_id,attribs) VALUES('x@a.example',1,'{"n":1}'),('X@a.example',1,'{"n":1}'),('x@a.example',2,'{"n":1}')`)
	return ids
}

func complete(t *testing.T, s *Store, id int64) Run {
	t.Helper()
	for i := 0; i < 1000; i++ {
		run, err := s.Step(context.Background(), 1, id)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != "scanning" && run.State != "pairing" {
			return run
		}
	}
	t.Fatal("run never completed")
	return Run{}
}

func findings(t *testing.T, s *Store, runID int64, class string) []Finding {
	t.Helper()
	out, _, err := s.Findings(context.Background(), FindingQuery{RunID: runID, Class: class, Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func byKey(list []Finding, keyType string) *Finding {
	for i := range list {
		if list[i].KeyType == keyType {
			return &list[i]
		}
	}
	return nil
}

func TestFullRunIsCursoredAndClassifiesDeterministically(t *testing.T) {
	s, db := fixture(t)
	ids := seed(t, db)
	scanBatch, pairBatch = 2, 2 // force many cursor pages
	t.Cleanup(func() { scanBatch, pairBatch = 500, pairBatchDefault })
	ctx := context.Background()
	scope := Scope{Kinds: AllKinds}
	run, err := s.CreateRun(ctx, 1, scope, "run-key-0000000001")
	if err != nil || !run.Full || run.Total != 7+2+3 {
		t.Fatalf("real total: %+v %v", run, err)
	}
	if _, err := s.CreateRun(ctx, 1, scope, "run-key-0000000002"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second concurrent run: %v", err)
	}
	if again, err := s.CreateRun(ctx, 1, scope, "run-key-0000000001"); err != nil || again.ID != run.ID {
		t.Fatal("idempotent run create")
	}
	// Rows added after the snapshot are not part of this run.
	company(t, db, "Late Corp", "late.example", `{}`)
	run = complete(t, s, run.ID)
	if run.State != "completed" || run.Processed != run.Total || run.Failures != 0 {
		t.Fatalf("processed must equal the snapshot total: %+v", run)
	}
	exact := findings(t, s, run.ID, "exact")
	if len(exact) != 2 || run.Duplicates != 2 {
		t.Fatalf("exact findings %d duplicates %d", len(exact), run.Duplicates)
	}
	acme := byKey(exact, "company_exact")
	if acme == nil || len(acme.Members) != 2 || acme.Members[0].ID != ids["a1"] || acme.Members[1].ID != ids["a2"] {
		t.Fatalf("acme exact pair %+v", acme)
	}
	if byKey(exact, "contact_exact") == nil {
		t.Fatal("case-variant contact copy in one group must be exact")
	}
	conflicts := findings(t, s, run.ID, "conflict")
	if c := byKey(conflicts, "company_identity"); c == nil || len(c.Members) != 3 || run.Conflicts != 1 {
		t.Fatalf("same strategy+name+domain with different data must be a conflict: %+v", conflicts)
	}
	review := findings(t, s, run.ID, "review")
	want := map[string]string{"company_domain": "same_domain", "contact_email": "same_email_in_different_groups_never_auto", "whatsapp_phone": "different_whatsapp_accounts_never_merged"}
	for key, reason := range want {
		f := byKey(review, key)
		if f == nil || !containsString(f.Reasons, reason) {
			t.Fatalf("review %s with %s missing: %+v", key, reason, review)
		}
	}
	delta := byKey(review, "company_exact")
	if delta == nil || !containsString(delta.Reasons, "has_whatsapp_identity") {
		t.Fatalf("exact copy with WhatsApp history must stay review: %+v", review)
	}
	// A filtered run never widens to kinds that cannot honour the filter.
	filtered, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds, StrategyID: 1}, "run-key-0000000003")
	if err != nil || filtered.Full || filtered.Snapshot[KindContact].Applicable || filtered.Snapshot[KindContact].SkippedReason != "filter_not_applicable" {
		t.Fatalf("filtered scope: %+v %v", filtered.Snapshot, err)
	}
	if _, err := s.Cancel(ctx, 1, filtered.ID); err != nil {
		t.Fatal(err)
	}
}

func originals(t *testing.T, db gdb.DB) string {
	t.Helper()
	var out []string
	for _, table := range []string{"okwhip_sourcing_companies", "bm_contacts", "okwhip_whatsapp_identities", "okwhip_suppressions"} {
		rows, err := db.GetAll(context.Background(), `SELECT * FROM `+table+` ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(rows)
		out = append(out, string(raw))
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func TestAutoCleanArchivesLogicallyAndUndoKeepsLaterChanges(t *testing.T) {
	s, db := fixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true") // exercise the suppression-first lock
	ids := seed(t, db)
	ctx := context.Background()
	if o, err := s.Overview(ctx); err != nil || len(o.Kinds) != 5 || o.Kinds[0].Total != 7 || !o.Kinds[0].Available || o.ScopeNote == "" {
		t.Fatalf("overview: %+v %v", o, err)
	}
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-0000000010")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	before := originals(t, db)
	result, err := s.AutoClean(ctx, 1, run.ID, 50)
	if err != nil || result.Applied != 2 || result.Archived != 2 || !result.Done {
		t.Fatalf("auto clean: %+v %v", result, err)
	}
	if again, _ := s.AutoClean(ctx, 1, run.ID, 50); again.Applied != 0 {
		t.Fatalf("auto clean must be idempotent: %+v", again)
	}
	if originals(t, db) != before {
		t.Fatal("clean-up modified original rows")
	}
	archivedRows, err := db.GetArray(ctx, `SELECT entity_id FROM okwhip_customer_audit_archive WHERE kind='company' AND active`)
	if archived := len(archivedRows); err != nil || archived != 1 || archivedRows[0].Int64() != ids["a2"] {
		t.Fatalf("archived companies %v %v", archivedRows, err)
	}
	// A new run skips logically archived records.
	second, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-0000000011")
	if err != nil {
		t.Fatal(err)
	}
	second = complete(t, s, second.ID)
	if second.SkippedArchived != 1 || byKey(findings(t, s, second.ID, "exact"), "company_exact") != nil {
		t.Fatalf("archived copy must be skipped: %+v", second)
	}
	// Later edit and opt-out after the archive; undo must not overwrite them.
	exec(t, db, `UPDATE okwhip_sourcing_companies SET version=version+1,data='{"type":"bakery","note":"edited later"}',updated_at=200 WHERE id=?`, ids["a2"])
	exec(t, db, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('email','x@a.example','unsubscribe','test',1,1,'test')`)
	acme := byKey(findings(t, s, run.ID, ""), "company_exact")
	if acme == nil || acme.Status != "archived" {
		t.Fatalf("finding status: %+v", acme)
	}
	afterEdits := originals(t, db)
	undo, err := s.Undo(ctx, 1, acme.ActionID, "undo-key-000000000001")
	if err != nil || len(undo.LaterChanged) != 1 || undo.LaterChanged[0] != ids["a2"] {
		t.Fatalf("undo: %+v %v", undo, err)
	}
	if originals(t, db) != afterEdits {
		t.Fatal("undo overwrote later changes or the opt-out")
	}
	if replay, err := s.Undo(ctx, 1, acme.ActionID, "undo-key-000000000001"); err != nil || !replay.Replayed {
		t.Fatalf("undo replay: %+v %v", replay, err)
	}
	if _, err := s.Undo(ctx, 1, acme.ActionID, "undo-key-000000000002"); !errors.Is(err, ErrStale) {
		t.Fatalf("second undo with another key: %v", err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_archive WHERE kind='company' AND active`); n.Int() != 0 {
		t.Fatal("undo must deactivate the archive")
	}
	reopened := byKey(findings(t, s, run.ID, ""), "company_exact")
	if reopened.Status != "open" {
		t.Fatalf("finding must reopen: %+v", reopened)
	}
	// Re-applying the reopened finding now sees the later edit as stale.
	ids2 := memberIDs(reopened.Members)
	if _, err := s.Decide(ctx, 1, Decision{FindingID: reopened.ID, FindingVersion: reopened.Version, Decision: "archive", CanonicalID: ids2[0], ArchiveIDs: ids2[1:], IdempotencyKey: "decide-key-00000000001"}); !errors.Is(err, ErrStale) {
		t.Fatalf("edited member must make the finding stale: %v", err)
	}
	if f := byKey(findings(t, s, run.ID, ""), "company_exact"); f.Status != "stale" {
		t.Fatalf("finding must be marked stale: %+v", f)
	}
}

func TestManualDecisionsFollowTheRules(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	run, _ := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-0000000020")
	run = complete(t, s, run.ID)
	review := findings(t, s, run.ID, "review")
	wa := byKey(review, "whatsapp_phone")
	ids := memberIDs(wa.Members)
	if _, err := s.Decide(ctx, 1, Decision{FindingID: wa.ID, FindingVersion: wa.Version, Decision: "archive", CanonicalID: ids[0], ArchiveIDs: ids[1:], IdempotencyKey: "decide-key-00000000010"}); !errors.Is(err, ErrRefused) {
		t.Fatalf("WhatsApp identities must never be archived: %v", err)
	}
	cross := byKey(review, "contact_email")
	cids := memberIDs(cross.Members)
	if _, err := s.Decide(ctx, 1, Decision{FindingID: cross.ID, FindingVersion: cross.Version, Decision: "archive", CanonicalID: cids[0], ArchiveIDs: cids[1:], IdempotencyKey: "decide-key-00000000011"}); !errors.Is(err, ErrRefused) {
		t.Fatalf("same email in another group must not be archived: %v", err)
	}
	link := Decision{FindingID: wa.ID, FindingVersion: wa.Version, Decision: "link", CanonicalID: ids[0], IdempotencyKey: "decide-key-00000000012"}
	first, err := s.Decide(ctx, 1, link)
	if err != nil || first.Decision != "link" || len(first.Archived) != 0 {
		t.Fatalf("link: %+v %v", first, err)
	}
	if replay, err := s.Decide(ctx, 1, link); err != nil || !replay.Replayed || replay.ActionID != first.ActionID {
		t.Fatalf("idempotent replay: %+v %v", replay, err)
	}
	other := link
	other.Decision = "dismiss"
	if _, err := s.Decide(ctx, 1, other); !errors.Is(err, ErrIdempotency) {
		t.Fatalf("same key, different request: %v", err)
	}
	// Live edit between scan and decision makes the conflict stale.
	conflict := byKey(findings(t, s, run.ID, "conflict"), "company_identity")
	exec(t, db, `UPDATE okwhip_sourcing_companies SET version=version+1,updated_at=300 WHERE id=?`, conflict.Members[2].ID)
	if _, err := s.Decide(ctx, 1, Decision{FindingID: conflict.ID, FindingVersion: conflict.Version, Decision: "link", CanonicalID: conflict.Members[0].ID, IdempotencyKey: "decide-key-00000000013"}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale conflict: %v", err)
	}
}

func TestAISuggestionsNeedEvidenceAndAreNeverRetriedAutomatically(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	run, _ := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-0000000030")
	run = complete(t, s, run.ID)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		var input struct {
			Records []map[string]interface{} `json:"records"`
		}
		_ = json.Unmarshal([]byte(body.Messages[1].Content), &input)
		id := int64(input.Records[0]["member_id"].(float64))
		content := fmt.Sprintf(`{"decision":"same_entity","confidence":0.7,"reasons":[{"text":"Same domain and similar name.","evidence":[{"member_id":%d,"field":"domain"}]}]}`, id)
		if n%2 == 0 { // invalid: guesses contact data
			content = fmt.Sprintf(`{"decision":"same_entity","confidence":0.9,"reasons":[{"text":"Write to sales@acme.example","evidence":[{"member_id":%d,"field":"domain"}]}]}`, id)
		}
		if n == 3 { // invalid: evidence points at a field the member does not have
			content = fmt.Sprintf(`{"decision":"different","confidence":0.5,"reasons":[{"text":"Different owners.","evidence":[{"member_id":%d,"field":"owner"}]}]}`, id)
		}
		resp, _ := json.Marshal(map[string]interface{}{"choices": []map[string]interface{}{{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": content}}},
			"usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
		w.Write(resp)
	}))
	t.Cleanup(server.Close)
	oldLoad, oldClient := loadModel, newModelClient
	loadModel = func(supplier, model string) (modelConfig, error) {
		if supplier != "deepseek" {
			return modelConfig{}, ErrModel
		}
		return modelConfig{Supplier: supplier, Model: model, Key: "synthetic", BaseURL: server.URL}, nil
	}
	newModelClient = func(string) (*http.Client, error) { return server.Client(), nil }
	t.Cleanup(func() { loadModel, newModelClient = oldLoad, oldClient })
	if _, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "unsaved", Model: "m"}); !errors.Is(err, ErrModel) {
		t.Fatalf("unsaved model: %v", err)
	}
	open := run.Conflicts + run.Reviews
	result, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "deepseek-flash", Limit: 10})
	if err != nil || int64(result.Suggested+result.Failed) != open || result.Failed == 0 || result.Suggested == 0 || result.Remaining != 0 {
		t.Fatalf("suggest: %+v %v (open %d)", result, err, open)
	}
	after, _ := s.GetRun(ctx, run.ID)
	if after.AICalls != open || after.AIInputTokens != 100*open || after.AIFailures != int64(result.Failed) {
		t.Fatalf("usage must be recorded: %+v", after)
	}
	paid := calls.Load()
	if again, _ := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "deepseek-flash"}); again.Suggested+again.Failed != 0 || calls.Load() != paid {
		t.Fatal("failed findings must not be retried automatically")
	}
	failedRows, err := db.GetArray(ctx, `SELECT id FROM okwhip_customer_audit_findings WHERE run_id=? AND ai_status='failed' ORDER BY id LIMIT 1`, run.ID)
	if err != nil || len(failedRows) != 1 {
		t.Fatal(err)
	}
	failedIDs := []int64{failedRows[0].Int64()}
	if retry, _ := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "deepseek-flash", FindingIDs: failedIDs}); retry.Suggested+retry.Failed != 1 || calls.Load() != paid+1 {
		t.Fatalf("explicit manual retry: %+v", retry)
	}
	// Suggestions never change status or archive anything.
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_findings WHERE run_id=? AND status<>'open'`, run.ID); n.Int() != 0 {
		t.Fatal("AI must not decide")
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_archive`); n.Int() != 0 {
		t.Fatal("AI must not archive")
	}
}

func TestValidateAIRejectsContactGuessesAndBadEvidence(t *testing.T) {
	members := []Member{{ID: 7, Summary: map[string]interface{}{"id": 7, "name": "Acme", "domain": ""}}}
	good := `{"decision":"unsure","confidence":0.2,"reasons":[{"text":"Names match.","evidence":[{"member_id":7,"field":"name"}]}]}`
	if _, err := validateAI(good, members); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"decision":"merge","confidence":0.2,"reasons":[{"text":"x","evidence":[{"member_id":7,"field":"name"}]}]}`,
		`{"decision":"unsure","confidence":2,"reasons":[{"text":"x","evidence":[{"member_id":7,"field":"name"}]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"call +1 555 000 0001","evidence":[{"member_id":7,"field":"name"}]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"see https://acme.example","evidence":[{"member_id":7,"field":"name"}]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"x","evidence":[{"member_id":8,"field":"name"}]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"x","evidence":[{"member_id":7,"field":"domain"}]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"x","evidence":[]}]}`,
		`{"decision":"unsure","confidence":0.2,"reasons":[{"text":"x","evidence":[{"member_id":7,"field":"name"}]}],"sql":"DELETE"}`,
	} {
		if _, err := validateAI(bad, members); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestBatchFilterIncludesMultiSourceImportMembers(t *testing.T) {
	s, db := fixture(t)
	ids := seed(t, db)
	ctx := context.Background()
	exec(t, db, `UPDATE okwhip_sourcing_companies SET import_batch_id=9 WHERE id=?`, ids["a1"])
	only, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}, ImportBatchID: 9}, "run-key-0000000040")
	// The member table now always exists; the legacy column still counts.
	if err != nil || only.Total != 1 || !only.Scope.ImportMembers {
		t.Fatalf("legacy batch column only: %+v %v", only, err)
	}
	_, _ = s.Cancel(ctx, 1, only.ID)
	exec(t, db, `INSERT INTO okwhip_sourcing_imports(id,strategy_id,strategy_version,source,source_kind,source_name,terms_note,file_name,canonical_payload_sha256,column_mapping,columns,row_count,retrieved_at,created_at,updated_at)
 VALUES(9,1,1,'upload','customs','Synthetic customs','n','customs.csv','h','{}','[]',3,1,1,1) ON CONFLICT DO NOTHING`)
	exec(t, db, `INSERT INTO okwhip_sourcing_import_members(batch_id,company_id,source_row,disposition,content_hash,created_at,updated_at) VALUES(9,?,1,'reused','h',1,1),(9,?,2,'created','h2',1,1)`, ids["a2"], ids["b1"])
	multi, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}, ImportBatchID: 9}, "run-key-0000000041")
	if err != nil || multi.Total != 3 || !multi.Scope.ImportMembers {
		t.Fatalf("multi-source batch: %+v %v", multi, err)
	}
	multi = complete(t, s, multi.ID)
	if multi.Processed != 3 || byKey(findings(t, s, multi.ID, "exact"), "company_exact") == nil {
		t.Fatalf("batch run must still find the copy reached through import members: %+v", multi)
	}
}
