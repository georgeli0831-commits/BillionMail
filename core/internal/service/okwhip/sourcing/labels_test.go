package sourcing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestTaxonomyFilterVersionsAndImport(t *testing.T) {
	old := testConfig().Filters
	raw := marshal(old)
	if strings.Contains(raw, "company_type_labels") {
		t.Fatal("v1 hash changed")
	}
	var decoded Filters
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil || marshal(decoded) != raw {
		t.Fatal("v1 replay changed", err)
	}
	illegal := strings.TrimSuffix(raw, "}") + `,"company_type_labels":[]}`
	if json.Unmarshal([]byte(illegal), &decoded) == nil {
		t.Fatal("v2 field entered v1 even empty")
	}
	old.CompanyTypeLabels = []string{"Kitchen equipment group"}
	if ValidateFilters(old) == nil {
		t.Fatal("typed custom label entered v1")
	}
	old.SchemaVersion = 2
	if err := ValidateFilters(old); err != nil {
		t.Fatal(err)
	}
	old.CompanyTypeLabels = []string{strings.Repeat("界", 101)}
	if ValidateFilters(old) == nil {
		t.Fatal("oversized custom label")
	}
	input := testImport()
	input.Columns = append(input.Columns, "Custom type")
	input.Mapping["company_type_label"] = 4
	input.Rows[0] = append(input.Rows[0], "Specialist culinary distributor")
	actor := testActor("taxonomy-import")
	actor.Source = "mcp_rows"
	rows, preview, err := validateImport(input, actor)
	if err != nil || preview.ErrorsTotal != 0 || len(rows) != 1 || rows[0].Company.CompanyType != "unknown" || rows[0].Company.CompanyTypeLabel != "Specialist culinary distributor" {
		t.Fatalf("custom import: %v %+v", err, preview)
	}
	// A hand-entered label is not a standard code or approval fact.
	value := testCompany("Synthetic")
	value.CompanyType = "invented_code"
	value.CompanyTypeLabel = "Manual"
	if _, err := validateCompany(value); err == nil {
		t.Fatal("custom label loosened enum")
	}
}

func TestTaxonomyConcurrentPersistenceAndArchiveKeepsSnapshots(t *testing.T) {
	store := fixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			spelling := []string{"Ｃｕｌｉｎａｒｙ  Wholesale", "culinary wholesale"}[index%2]
			result, err := store.SaveLabel(ctx, "company_type", spelling, testActor("taxonomy-concurrent-"+string(rune('a'+index))))
			if err != nil {
				errs <- err
				return
			}
			ids <- result.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var expected int64
	for id := range ids {
		if expected != 0 && id != expected {
			t.Fatal("concurrent normalized duplicates")
		}
		expected = id
	}
	if count(t, store.DB, "okwhip_sourcing_labels") != 1 {
		t.Fatal("duplicated labels")
	}
	page, err := store.ListLabels(ctx, "company_type", "CULINARY", 50, 0)
	if err != nil || page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("list %+v %v", page, err)
	}
	item := page.List[0]
	strategy := createStrategy(t, store, "taxonomy-strategy")
	custom := testCompany("Synthetic custom buyer")
	custom.CompanyType = "unknown"
	custom.CompanyTypeLabel = item.Label
	detail, err := store.CreateCompany(ctx, strategy.ID, strategy.Version, custom, testActor("taxonomy-candidate"))
	if err != nil {
		t.Fatal(err)
	}
	before := marshal(detail.Company.CompanyInput)
	archived, err := store.ArchiveLabel(ctx, item.ID, item.Version, testActor("taxonomy-archive"))
	if err != nil || archived.Status != "archived" {
		t.Fatal(archived, err)
	}
	again, err := store.ArchiveLabel(ctx, item.ID, item.Version, testActor("taxonomy-archive"))
	if err != nil || again.Version != archived.Version {
		t.Fatal("archive replay changed", err)
	}
	if _, err := store.ArchiveLabel(ctx, item.ID, item.Version, testActor("taxonomy-stale-version")); !errors.Is(err, ErrConflict) {
		t.Fatal("stale version allowed", err)
	}
	after, err := store.GetCompany(ctx, detail.Company.ID)
	if err != nil || marshal(after.Company.CompanyInput) != before {
		t.Fatal("archive mutated customer snapshot", err)
	}
	page, err = store.ListLabels(ctx, "company_type", "", 50, 0)
	if err != nil || page.Total != 0 {
		t.Fatal("archived option returned", err)
	}
	restored, err := store.SaveLabel(ctx, "company_type", "culinary wholesale", testActor("taxonomy-restore"))
	if err != nil || restored.ID != item.ID || restored.Version != archived.Version+1 {
		t.Fatal("restore duplicated option", err)
	}
	// Dictionary changes never approve a custom or otherwise unknown buyer.
	detail = contactCandidate(t, store, detail, "public@synthetic.example.invalid", "taxonomy-contact")
	_, err = store.Approve(ctx, detail.Company.ID, detail.Company.Version, detail.Contacts[0].ID, true, testActor("taxonomy-approve"))
	if !errors.Is(err, ErrApproval) {
		t.Fatal("custom string promoted to approval", err)
	}
}

func TestTaxonomyKindsQueriesAndOwnerBoundary(t *testing.T) {
	store := fixture(t)
	ctx := context.Background()
	for _, kind := range []string{"industry", "product"} {
		if _, err := store.SaveLabel(ctx, kind, "100%_literal", testActor("taxonomy-kind-"+kind)); err != nil {
			t.Fatal(err)
		}
	}
	page, err := store.ListLabels(ctx, "industry", "%_", 50, 0)
	if err != nil || page.Total != 1 {
		t.Fatal("literal query", err)
	}
	page, err = store.ListLabels(ctx, "product", "literal", 50, 0)
	if err != nil || page.Total != 1 {
		t.Fatal("separate vocabularies", err)
	}
	denied := testActor("taxonomy-mcp-denied")
	denied.Source = "mcp_rows"
	denied.Owner = false
	if _, err := store.SaveLabel(ctx, "product", "Forbidden", denied); err == nil {
		t.Fatal("MCP vocabulary write")
	}
	if _, err := store.SaveLabel(ctx, "invented", "Forbidden", testActor("taxonomy-invalid-kind")); err == nil {
		t.Fatal("unknown kind")
	}
	if _, err := store.SaveLabel(ctx, "product", strings.Repeat("中", 101), testActor("taxonomy-long-label")); err == nil {
		t.Fatal("oversize label")
	}
}
