package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"fmt"
	"testing"
	"time"
)

func evidence(t *testing.T, s *Store, id int64, field, value, url, label string) {
	t.Helper()
	now := time.Now().Unix()
	input := sourcing.EvidenceInput{Field: field, Value: value, SourceURL: url, Label: label, Kind: "web_page", Excerpt: "Recorded contact: " + value, RetrievedAt: now}
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES (?,CAST(? AS JSONB),?,?)`, id, encoded(input), now, now)
}
func TestPostgresChannelsRealIdentitiesFollowupsAndFrozenState(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	link := candidate(t, data, strategy, "Bakery link", "US", "buyer", "candidate-link")
	phone := candidate(t, data, strategy, "Bakery phone", "US", "buyer", "candidate-phone")
	missing := candidate(t, data, strategy, "Bakery missing", "US", "buyer", "candidate-missing")
	unknown := candidate(t, data, strategy, "Bakery unknown", "US", "buyer", "candidate-unknown")
	candidate(t, data, strategy, "Bakery forwarder", "US", "forwarder", "candidate-forwarder")
	candidate(t, data, strategy, "Bakery foreign", "CA", "buyer", "candidate-foreign")
	evidence(t, s, link.Company.ID, "whatsapp_url", "https://wa.me/12025550100", "https://synthetic.example.invalid/contact", "fact")
	evidence(t, s, phone.Company.ID, "phone", "+12025550101", "https://synthetic.example.invalid/contact", "fact")
	evidence(t, s, unknown.Company.ID, "phone", "+12025550102", "", "fact")
	now := time.Now().Unix()
	for i := 0; i < 12; i++ {
		exec(t, s.DB, `INSERT INTO okwhip_whatsapp_identities(company_id,account_ref,user_id,phone,display_name,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`, link.Company.ID, "synthetic", fmt.Sprintf("user-%d", i), "", fmt.Sprintf("Identity %d", i), now, now)
	}
	rows, err := s.DB.GetAll(ctx, `SELECT id FROM okwhip_whatsapp_identities ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	// Task on identity 12 must count although only the first ten identities display.
	lastID := rows[11]["id"].Int64()
	for _, task := range []struct {
		status string
		due    int64
	}{{"open", now - 30}, {"open", now + 300}, {"done", now - 40}} {
		exec(t, s.DB, `INSERT INTO okwhip_whatsapp_tasks(identity_id,title,due_at,status,created_at,updated_at) VALUES (?,'Synthetic task',?,?,?,?)`, lastID, task.due, task.status, now, now)
	}
	in := input(strategy)
	in.Filters.Countries = []string{"US"}
	in.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	in.ChannelFilters = ChannelFilters{Availability: "whatsapp_link", Provenance: "sourced", Identity: "linked", Followup: "overdue"}
	page, err := s.Start(ctx, in, 50, actor("acquire-workspace"))
	if err != nil || len(page.Hits) != 1 || page.Hits[0].CompanyID != link.Company.ID {
		t.Fatalf("workspace %#v %v", page, err)
	}
	hit := page.Hits[0]
	if len(hit.Identities) != 10 || hit.IdentitiesTotal != 12 || hit.Followup.OpenCount != 2 || hit.Followup.OverdueCount != 1 || hit.Followup.DoneCount != 1 || hit.ChannelContacts.Contacts[0].PlatformVerified || hit.ChannelContacts.Contacts[0].ConsentStatus != "consent_unknown" {
		t.Fatal("invented or truncated workspace", hit)
	}
	exec(t, s.DB, `UPDATE okwhip_whatsapp_tasks SET status='done' WHERE identity_id=?`, lastID)
	exec(t, s.DB, `UPDATE okwhip_whatsapp_identities SET blocked=TRUE,version=2 WHERE company_id=?`, link.Company.ID)
	frozen, err := s.Results(ctx, page.Run.ID, "", 50)
	if err != nil || frozen.Hits[0].Followup.OverdueCount != 1 || frozen.Hits[0].Identities[0].Blocked {
		t.Fatal("workspace snapshot mutated", err)
	}
	in.ChannelFilters = ChannelFilters{Availability: "phone_only"}
	phones, err := s.Start(ctx, in, 50, actor("acquire-phoneonly"))
	if err != nil || len(phones.Hits) != 1 || phones.Hits[0].CompanyID != phone.Company.ID || len(phones.Unknowns) != 1 || phones.Unknowns[0].CompanyID != unknown.Company.ID {
		t.Fatal("phone-only", phones, err)
	}
	in.ChannelFilters = ChannelFilters{Availability: "missing"}
	absent, err := s.Start(ctx, in, 50, actor("acquire-missing"))
	if err != nil || len(absent.Hits) != 1 || absent.Hits[0].CompanyID != missing.Company.ID || len(absent.Unknowns) != 1 {
		t.Fatal("missing", absent, err)
	}
	in.ChannelFilters = ChannelFilters{Identity: "unlinked", Followup: "none"}
	unlinked, err := s.Start(ctx, in, 50, actor("acquire-unlinked"))
	if err != nil || len(unlinked.Hits) != 3 {
		t.Fatal("unlinked", unlinked, err)
	}
	if count(t, s.DB, "okwhip_whatsapp_identities") != 12 || count(t, s.DB, "bm_contacts") != 0 {
		t.Fatal("acquisition wrote operational data")
	}
}

func TestPostgresImportBatchLinkMustBelongToActualCompany(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	valid := candidate(t, data, strategy, "Synthetic import", "US", "buyer", "candidate-import-valid")
	forged := candidate(t, data, strategy, "Synthetic forged", "US", "buyer", "candidate-import-forged")
	now := time.Now().Unix()
	row, err := s.DB.GetOne(ctx, `INSERT INTO okwhip_sourcing_imports(strategy_id,strategy_version,source,source_kind,source_name,terms_note,file_name,column_mapping,columns,canonical_payload_sha256,row_count,retrieved_at,created_at,updated_at) VALUES (?,1,'mcp_rows','customs','Synthetic export','Synthetic authorization','synthetic.csv',CAST(? AS JSONB),CAST(? AS JSONB),?,1,?,?,?) RETURNING id`, strategy.ID, "{}", "[]", fmt.Sprintf("%064d", 1), now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	batch := row["id"].Int64()
	exec(t, s.DB, `UPDATE okwhip_sourcing_companies SET import_batch_id=?,import_row=2 WHERE id=?`, batch, valid.Company.ID)
	for _, id := range []int64{valid.Company.ID, forged.Company.ID} {
		input := sourcing.EvidenceInput{Field: "phone", Value: "+12025550103", Kind: "customs_shipment", Label: "fact", ImportBatchID: batch, ImportRow: 2}
		exec(t, s.DB, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES (?,CAST(? AS JSONB),?,?)`, id, encoded(input), now, now)
	}
	// Model startup migration of this legacy owner link before checking the
	// forged evidence. Only the actual company's source row becomes a member.
	for _, statement := range sourcing.ImportSchemaStatements() {
		exec(t, s.DB, statement)
	}
	in := input(strategy)
	in.ChannelFilters.Provenance = "sourced"
	page, err := s.Start(ctx, in, 50, actor("acquire-import-source"))
	if err != nil || len(page.Hits) != 1 || page.Hits[0].CompanyID != valid.Company.ID || len(page.Unknowns) != 1 || page.Unknowns[0].CompanyID != forged.Company.ID {
		t.Fatal(page, err)
	}
	p := page.Hits[0].ChannelContacts.Contacts[0].Provenance[0]
	if p.ImportBatchID != batch || p.ImportRow != 2 || p.ImportSourceName != "Synthetic export" || p.ImportFileName != "synthetic.csv" {
		t.Fatal("import provenance lost", p)
	}
}

func TestPostgresMailboxSuppressionDoesNotGrantOrBlockWhatsApp(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	company := candidate(t, data, strategy, "Synthetic independent channels", "US", "buyer", "candidate-email-suppressed")
	evidence(t, s, company.Company.ID, "whatsapp_url", "https://wa.me/12025550100", "https://synthetic.example.invalid/contact", "fact")
	now := time.Now().Unix()
	email := "synthetic-channel@example.invalid"
	contact := sourcing.ContactInput{Email: email, VerificationStatus: "unverified", EmailSourceKind: "company_site", EmailSourceURL: "https://synthetic.example.invalid/contact"}
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES (?,?,CAST(? AS JSONB),?,?)`, company.Company.ID, email, encoded(contact), now, now)
	exec(t, s.DB, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email',?,'Synthetic channel opt-out','test',?,?,'synthetic')`, email, now, now)
	in := input(strategy)
	in.ChannelFilters.Availability = "whatsapp_link"
	page, err := s.Start(ctx, in, 50, actor("acquire-email-independent"))
	if err != nil || len(page.Hits) != 1 || page.Run.Counts.Excluded != 0 || !page.Hits[0].ContactSuppressed || page.Hits[0].ChannelContacts.Contacts[0].ConsentStatus != "consent_unknown" {
		t.Fatal("mail opt-out changed WA policy", page.Run, err)
	}
	in.Filters.PublicEmail = "missing"
	mismatch, err := s.Start(ctx, in, 50, actor("acquire-email-presence"))
	if err != nil || mismatch.Run.Counts.Failed != 1 || mismatch.Total != 0 {
		t.Fatal("email filter lost real suppressed mailbox", mismatch.Run, err)
	}
}
