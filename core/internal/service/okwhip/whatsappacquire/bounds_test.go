package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func bulkCompanies(t *testing.T, s *Store, strategyID int64, count int) {
	t.Helper()
	now := time.Now().Unix()
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_companies(strategy_id,strategy_version,name,normalized_name,entity_role,data,created_at,updated_at)
 SELECT ?,1,'Synthetic bakery '||n,'synthetic bakery '||n,'buyer',jsonb_build_object('name','Synthetic bakery '||n,'entity_role','buyer','company_type','bakery','country','US'),?,? FROM generate_series(1,?) n`, strategyID, now, now, count)
}
func TestPostgresThousandCompanyAndByteBounds(t *testing.T) {
	s, _, strategy := fixture(t)
	ctx := context.Background()
	bulkCompanies(t, s, strategy.ID, 1001)
	page, err := s.Start(ctx, input(strategy), 50, actor("acquire-thousand-cap"))
	if err != nil || page.Run.Counts.Scanned != 1000 || page.Total != 1000 || !page.Run.SourceTruncated || page.Run.TruncationReason != "max_companies" {
		t.Fatalf("company cap total=%d run=%#v err=%v", page.Total, page.Run, err)
	}
	if page.Run.BudgetUsed.LocalRows != 1000 || page.Run.BudgetUsed.WebPages != 0 || page.Run.BudgetUsed.Tokens != 0 {
		t.Fatal("local budgets", page.Run.BudgetUsed)
	}
	// Populate twenty thousand evidence records using bounded source-sized values.
	// The result budget must stop before materializing all of these contacts.
	now := time.Now().Unix()
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at)
 SELECT c.id,jsonb_build_object('field','phone','value','+1202'||lpad(n::text,7,'0'),'label','fact','kind','web_page','source_url','https://synthetic.example.invalid/contact','excerpt','+1202'||lpad(n::text,7,'0')||' '||repeat('x',900),'retrieved_at',CAST(? AS BIGINT)),?,?
 FROM (SELECT id FROM okwhip_sourcing_companies WHERE strategy_id=? ORDER BY id DESC LIMIT 100) c CROSS JOIN generate_series(1,200) n`, now, now, now, strategy.ID)
	in := input(strategy)
	in.ChannelFilters.Availability = "phone_only"
	bounded, err := s.Start(ctx, in, 50, actor("acquire-snapshot-byte-cap"))
	if err != nil || !bounded.Run.SourceTruncated || bounded.Run.TruncationReason != "snapshot_bytes" || bounded.Run.Counts.Omitted != 1 || bounded.Total == 0 || bounded.Total >= 100 {
		t.Fatal("byte cap", bounded.Run, err)
	}
	rows, err := s.DB.GetAll(ctx, `SELECT data FROM okwhip_whatsapp_acquire_hits WHERE run_id=?`, bounded.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	size := len(encoded(bounded.Run))
	for _, row := range rows {
		var hit Hit
		if err := json.Unmarshal(row["data"].Bytes(), &hit); err != nil {
			t.Fatal(err)
		}
		size += len(encoded(hit))
	}
	if size > maxSnapshotBytes || len(rows) != bounded.Total || bounded.Run.Counts.Scanned != bounded.Total+1 {
		t.Fatal("stored snapshot beyond cap", size, len(rows), bounded.Run.Counts)
	}
}
func TestPostgresEvidenceTruncationAndContactOverflowAreExplicit(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	company := candidate(t, data, strategy, "Synthetic bounded", "US", "buyer", "candidate-bounded")
	now := time.Now().Unix()
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) SELECT ?,jsonb_build_object('field','phone','value','+1202'||lpad(n::text,7,'0'),'label','fact','kind','web_page','source_url','https://synthetic.example.invalid/contact','excerpt','+1202'||lpad(n::text,7,'0'),'retrieved_at',CAST(? AS BIGINT)),?,? FROM generate_series(1,201) n`, company.Company.ID, now, now, now)
	in := input(strategy)
	in.ChannelFilters.Availability = "phone_only"
	page, err := s.Start(ctx, in, 50, actor("acquire-truncated-evidence"))
	if err != nil || len(page.Hits) != 0 || len(page.Unknowns) != 1 || !page.Unknowns[0].ChannelContacts.Truncated {
		t.Fatal("truncated claimed fully matched", page.Run, err)
	}
	if len(page.Unknowns[0].ChannelContacts.Contacts) != 200 {
		t.Fatal("contact extraction beyond bound")
	}
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) SELECT ?,'synthetic-'||n||'@example.invalid',jsonb_build_object('email','synthetic-'||n||'@example.invalid'),?,? FROM generate_series(1,51) n`, company.Company.ID, now, now)
	p, err := s.Start(ctx, in, 50, actor("acquire-overflow-contacts"))
	var validation *sourcing.ValidationError
	if !errors.As(err, &validation) || p.Run.ID != "" {
		t.Fatal("overflow treated as false absence")
	}
	if count(t, s.DB, "okwhip_whatsapp_acquire_runs") != 1 {
		t.Fatal("overflow left partial run")
	}
}

func TestPostgresTruncatedEvidenceKeepsKnownCountryMismatch(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	company := candidate(t, data, strategy, "Synthetic bakery Canada", "CA", "buyer", "candidate-known-country")
	now := time.Now().Unix()
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) SELECT ?,jsonb_build_object('field','products','value','synthetic bakery','label','fact','kind','web_page','source_url','https://synthetic.example.invalid/contact'),?,? FROM generate_series(1,201) n`, company.Company.ID, now, now)
	in := input(strategy)
	in.Filters.Countries = []string{"US"}
	page, err := s.Start(ctx, in, 50, actor("acquire-truncated-known-country"))
	if err != nil || len(page.Unknowns) != 0 || page.Total != 0 || page.Run.Counts.Failed != 1 {
		t.Fatal("known country mismatch downgraded", page.Run, err)
	}
	in.Filters.Countries = nil
	in.Filters.IncludeAll = []sourcing.Keyword{{Term: "never recorded keyword", Match: "exact"}}
	page, err = s.Start(ctx, in, 50, actor("acquire-truncated-keyword"))
	if err != nil || len(page.Unknowns) != 1 || page.Run.Counts.Failed != 0 || page.Unknowns[0].Conditions[0].Status != "unknown" {
		t.Fatal("unread evidence keyword claimed failed", page.Run, err)
	}
}
