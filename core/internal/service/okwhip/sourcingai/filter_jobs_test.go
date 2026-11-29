package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"testing"
)

func TestKnownFilterMismatchSkipsResearchProviders(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	company := f.company.Company.CompanyInput
	company.Country = "CA"
	updated, err := sourcing.NewStore(f.db).UpdateCompany(ctx, f.company.Company.ID, f.company.Company.Version, company, f.actor("filter-known-country"))
	if err != nil {
		t.Fatal(err)
	}
	f.company = updated
	input := f.input("research")
	input.Filters.Countries = []string{"US"}
	run, err := f.store.Start(ctx, input, f.p, f.actor("filter-country-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "filtered_out" || result.Companies[0].FilterResult.Classification != "failed" || f.modelCalls.Load() != 0 || f.fetchCalls.Load() != 0 {
		t.Fatal("known country mismatch consumed external budget")
	}
}

func TestUnknownPublicEmailCanBecomeStrictlyMatchedAfterResearch(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	input := f.input("research")
	input.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	input.Filters.PublicEmail = "required"
	before := CompanyResult{}
	stop, err := updateEvaluation(f.company, job{Input: input, Strategy: f.strategy}, &before)
	if err != nil || stop || before.FilterResult.Classification != "unknown" {
		t.Fatal("missing public source was not initially unknown")
	}
	run, err := f.store.Start(ctx, input, f.p, f.actor("filter-email-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].FilterResult.Classification != "matched" || f.modelCalls.Load() != 1 {
		t.Fatal("new public contact did not reevaluate exact filters")
	}
	found := false
	for _, condition := range result.Companies[0].FilterResult.Conditions {
		if condition.Field == "public_email" && condition.Status == "matched" && condition.EvidenceStatus == "cited" && len(condition.Evidence) > 0 {
			found = true
		}
	}
	if !found || !includes(result.Companies[0].FilterResult.Applied, "public_email") {
		t.Fatal("applied filter evidence was not persisted")
	}
}

func TestAITypeInferenceKeepsStrictRecordedTypeUnknown(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	input := f.input("research")
	input.Filters.CompanyTypes = []string{"bakery"}
	run, err := f.store.Start(ctx, input, f.p, f.actor("filter-type-inference-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].FilterResult.Classification != "unknown" {
		t.Fatal("type inference became strict filter proof")
	}
	current, err := sourcing.NewStore(f.db).GetCompany(ctx, f.company.Company.ID)
	if err != nil || current.Company.CompanyType != "unknown" || result.Companies[0].Screening.FoodFit.Value == nil {
		t.Fatal("record changed or independent inference score lost")
	}
}

func TestNewRecordedContactCanFailMissingEmailFilter(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	input := f.input("research")
	input.Filters.PublicEmail = "missing"
	run, err := f.store.Start(ctx, input, f.p, f.actor("filter-email-no-longer-missing"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "filtered_out" || result.Companies[0].FilterResult.Classification != "failed" || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("filter was not reevaluated after contact enrichment")
	}
}

func TestSuppressionAddedDuringFetchStopsModelWithoutCompanyVersionChange(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	original := f.store.fetch
	f.store.fetch = func(ctx context.Context, url string, before func(context.Context) error) (sourcingweb.Page, error) {
		page, err := original(ctx, url, before)
		if err != nil {
			return page, err
		}
		_, err = suppression.NewStore(f.db).Add(ctx, suppression.Input{Kind: "domain", Value: "example.com", Reason: "Synthetic opt-out during research", Source: "fixture"}, suppression.Actor{ID: 1, IdempotencyKey: "filter-live-domain-suppression"})
		return page, err
	}
	run, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("filter-live-policy-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].FilterResult.Classification != "excluded" || f.modelCalls.Load() != 0 || f.fetchCalls.Load() != 1 {
		t.Fatal("new suppression was missed between fetch and model call")
	}
	current, err := sourcing.NewStore(f.db).GetCompany(ctx, f.company.Company.ID)
	if err != nil || current.Company.Version != f.company.Company.Version {
		t.Fatal("policy-only fixture changed company version")
	}
}
