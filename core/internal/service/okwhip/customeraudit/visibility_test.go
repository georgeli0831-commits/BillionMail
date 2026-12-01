package customeraudit

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func listedCompanies(t *testing.T, db gdb.DB) map[int64]bool {
	t.Helper()
	page, err := sourcing.NewStore(db).ListCompanies(context.Background(), 0, "", "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]bool{}
	for _, c := range page.List {
		out[c.ID] = true
	}
	if page.Total != len(page.List) {
		t.Fatalf("total %d does not match the list %d", page.Total, len(page.List))
	}
	return out
}

func listedIdentities(t *testing.T, db gdb.DB, blockedOnly bool) map[int64]bool {
	t.Helper()
	page, err := whatsapp.NewStore(db).List(context.Background(), whatsapp.ListInput{BlockedOnly: blockedOnly, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]bool{}
	for _, identity := range page.List {
		out[identity.ID] = true
	}
	return out
}

func visibleContacts(t *testing.T, db gdb.DB) int {
	t.Helper()
	n, err := db.GetValue(context.Background(), `SELECT count(*) FROM bm_contacts WHERE `+auditarchive.Clause(true, auditarchive.Contact, "bm_contacts.id"))
	if err != nil {
		t.Fatal(err)
	}
	return n.Int()
}

// Other modules hide what the audit archived, keep opt-outs visible, and show
// the rows again after undo. Original rows are never changed.
func TestArchivedRecordsAreHiddenInOtherModulesUntilUndo(t *testing.T) {
	s, db := fixture(t)
	for _, flag := range []string{"U1", "U3", "BM4", "W1"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "true")
	}
	ids := seed(t, db)
	ctx := context.Background()
	// Two company contacts that differ only in email case are exact copies.
	exec(t, db, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES(?,'Buyer@cedar.example','{"email":"buyer@cedar.example"}',1,1),(?,'buyer@cedar.example','{"email":"buyer@cedar.example"}',1,1)`, ids["c1"], ids["c1"])
	if !listedCompanies(t, db)[ids["a2"]] || visibleContacts(t, db) != 3 {
		t.Fatal("nothing is hidden before an archive")
	}
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-visibility-01")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	before := originals(t, db)
	if result, err := s.AutoClean(ctx, 1, run.ID, 50); err != nil || result.Archived != 3 {
		t.Fatalf("auto clean: %+v %v", result, err)
	}
	listed := listedCompanies(t, db)
	if listed[ids["a2"]] || !listed[ids["a1"]] || len(listed) != 6 {
		t.Fatalf("company list after archive: %v", listed)
	}
	if visibleContacts(t, db) != 2 {
		t.Fatal("the archived same-group contact must be hidden")
	}
	// Reads by id still work: the record is hidden, not removed.
	if _, err := sourcing.NewStore(db).GetCompany(ctx, ids["a2"]); err != nil {
		t.Fatalf("archived company must stay readable by id: %v", err)
	}
	// Company detail keeps every contact for write paths and flags the copy.
	cedar, err := sourcing.NewStore(db).GetCompany(ctx, ids["c1"])
	if err != nil || len(cedar.Contacts) != 2 || cedar.Contacts[0].AuditArchived || !cedar.Contacts[1].AuditArchived {
		t.Fatalf("company detail contacts: %+v %v", cedar.Contacts, err)
	}
	// Prospects are never archived, so no module has a prospect to hide.
	if err := archiveAllowed(nil, KindProspect, entity{}, []int64{1}, nil); !errors.Is(err, ErrRefused) {
		t.Fatalf("prospect archive must be refused: %v", err)
	}

	// A WhatsApp identity archived directly: hidden while open, but shown
	// again once it is opted out, so opt-outs never disappear.
	var identityID int64
	if v, err := db.GetValue(ctx, `SELECT id FROM okwhip_whatsapp_identities WHERE company_id=?`, ids["b1"]); err != nil {
		t.Fatal(err)
	} else {
		identityID = v.Int64()
	}
	acme := byKey(findings(t, s, run.ID, ""), "company_exact")
	if acme == nil || acme.ActionID == 0 {
		t.Fatalf("auto-clean action missing: %+v", acme)
	}
	exec(t, db, `INSERT INTO okwhip_customer_audit_archive(kind,entity_id,canonical_id,action_id,created_at,updated_at) VALUES('whatsapp_identity',?,?,?,1,1)`, identityID, identityID+1000, acme.ActionID)
	if listedIdentities(t, db, false)[identityID] {
		t.Fatal("archived identity must be hidden")
	}
	exec(t, db, `UPDATE okwhip_whatsapp_identities SET consent_status='opted_out' WHERE id=?`, identityID)
	if !listedIdentities(t, db, false)[identityID] || !listedIdentities(t, db, true)[identityID] {
		t.Fatal("an opted-out identity must stay listed even when archived")
	}
	exec(t, db, `UPDATE okwhip_whatsapp_identities SET consent_status='unknown' WHERE id=?`, identityID)
	exec(t, db, `UPDATE okwhip_customer_audit_archive SET active=FALSE WHERE kind='whatsapp_identity'`)

	// Undo both auto-clean actions: everything is listed again.
	undone := 0
	for _, f := range findings(t, s, run.ID, "") {
		if f.Status != "archived" {
			continue
		}
		undone++
		if _, err := s.Undo(ctx, 1, f.ActionID, fmt.Sprintf("undo-key-visibility-%02d", undone)); err != nil {
			t.Fatal(err)
		}
	}
	if undone != 3 {
		t.Fatalf("expected three archive actions, undid %d", undone)
	}
	if cedar, _ := sourcing.NewStore(db).GetCompany(ctx, ids["c1"]); cedar.Contacts[1].AuditArchived {
		t.Fatal("undo must clear the contact flag")
	}
	if !listedCompanies(t, db)[ids["a2"]] {
		t.Fatal("undo must make the company listed again")
	}
	if visibleContacts(t, db) != 3 {
		t.Fatal("undo must make the contact visible again")
	}
	if originals(t, db) != before {
		t.Fatal("archive, hiding or undo changed original rows")
	}
}

func TestClauseIsANoOpWithoutTheArchiveTable(t *testing.T) {
	if got := auditarchive.Clause(false, auditarchive.Company, "c.id"); got != "TRUE" {
		t.Fatalf("got %q", got)
	}
}
