package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestUnknownExtrasAreDiscardedWithoutLosingStrictlyValidFacts(t *testing.T) {
	const private = "synthetic-untrusted-unknown-content"
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment.", RetrievedAt: time.Now().Unix()}
	unknown := modelFinding{Field: "company_type", Value: private, Label: "unknown", Quote: private, SourceURL: "https://not-seen.invalid/" + private}
	fact := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	findings, err := validateOutput(outputJSON(unknown, fact), []sourcingweb.Page{page})
	if err != nil || len(findings) != 2 {
		t.Fatal("unknown placeholder still invalidates an independently valid fact")
	}
	assertEmptyUnknown(t, findings[0])
	if findings[1].Label != "fact" || findings[1].Value != fact.Value || findings[1].Quote != fact.Quote || findings[1].SourceURL != fact.SourceURL {
		t.Fatal("valid fact was changed by unknown canonicalization")
	}
	raw, _ := json.Marshal(findings)
	if strings.Contains(string(raw), private) || strings.Contains(string(raw), "not-seen.invalid") {
		t.Fatal("discarded unknown content remained in the result")
	}
	// An unknown alone needs no source page and supplies no fetchable URL.
	findings, err = validateOutput(outputJSON(unknown), nil)
	if err != nil || len(findings) != 1 {
		t.Fatal("unknown acquired an evidence requirement")
	}
	assertEmptyUnknown(t, findings[0])
}

func assertEmptyUnknown(t *testing.T, finding Finding) {
	t.Helper()
	if finding.Label != "unknown" || finding.Value != "" || finding.Quote != "" || finding.SourceURL != "" || finding.RetrievedAt != 0 || finding.EvidenceID != 0 || len(finding.BasisEvidenceIDs) != 0 {
		t.Fatal("unknown gained a value, citation or evidence identity")
	}
}

func TestUnknownCanonicalizationDoesNotBypassOtherOutputGates(t *testing.T) {
	valid := modelFinding{Field: "products", Value: "unknown", Label: "unknown", Quote: "not found", SourceURL: "https://not-seen.invalid/"}
	for _, item := range []struct {
		name   string
		change func(*modelFinding)
		reason OutputErrorReason
	}{
		{"field", func(v *modelFinding) { v.Field = "send_mail" }, OutputField},
		{"value-bounds", func(v *modelFinding) { v.Value = strings.Repeat("v", 1001) }, OutputValueBounds},
		{"quote-bounds", func(v *modelFinding) { v.Quote = strings.Repeat("q", 1001) }, OutputQuoteBounds},
		{"label", func(v *modelFinding) { v.Label = "Unknown" }, OutputLabel},
		{"phone", func(v *modelFinding) { v.Field = "phone" }, OutputContactLabel},
		{"whatsapp", func(v *modelFinding) { v.Field = "whatsapp_url" }, OutputContactLabel},
	} {
		t.Run(item.name, func(t *testing.T) {
			candidate := valid
			item.change(&candidate)
			_, err := validateOutputForTarget(outputJSON(candidate), nil, targetWhatsApp, "bakery.example")
			assertOutputReason(t, err, item.reason)
		})
	}
	_, err := validateOutput(outputJSON(valid, valid), nil)
	assertOutputReason(t, err, OutputDuplicateField)
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment."}
	unknown := valid
	unknown.Field = "company_type"
	for _, item := range []struct {
		finding modelFinding
		reason  OutputErrorReason
	}{
		{modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: page.Text, SourceURL: "https://not-seen.invalid/"}, OutputSource},
		{modelFinding{Field: "products", Value: "imagined product", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}, OutputFactNotVerbatim},
		{modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: "Invented quotation", SourceURL: page.SourceURL}, OutputQuoteNotVerbatim},
	} {
		findings, err := validateOutput(outputJSON(unknown, item.finding), []sourcingweb.Page{page})
		assertOutputReason(t, err, item.reason)
		if len(findings) != 0 {
			t.Fatal("unknown canonicalization allowed an unverified fact")
		}
	}
}

func TestUnknownPromptRequiresOmissionOrEmptyUntrustedValues(t *testing.T) {
	for _, target := range []string{"", targetWhatsApp} {
		prompt := modelPromptForTarget("Synthetic", nil, 4096, target).Messages[0].Content
		if !strings.Contains(prompt, `omit unavailable fields or use label unknown with empty value, quote and source_url`) || !strings.Contains(prompt, "Unknown has no evidence") {
			t.Fatal("prompt does not explain the unknown contract")
		}
		if target == targetWhatsApp && !strings.Contains(prompt, "never label phone or whatsapp_url as unknown or inference") {
			t.Fatal("prompt weakened contact-only-fact policy")
		}
	}
	known := Finding{Field: "products", Value: "known product", Label: "fact", EvidenceID: 3}
	merged := mergeFinding([]Finding{known}, Finding{Field: "products", Label: "unknown", BasisEvidenceIDs: []int64{}})
	if len(merged) != 1 || merged[0].Value != known.Value || merged[0].EvidenceID != known.EvidenceID {
		t.Fatal("unknown replaced a known result")
	}
}

func TestUnknownExtrasNeverPersistFetchOrOverwriteKnownEvidence(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	known, err := sourcing.NewStore(f.db).AddEvidence(ctx, f.company.Company.ID, f.company.Company.Version, sourcing.EvidenceInput{Field: "company_type", Value: "bakery", Kind: "web_page", Label: "fact", SourceURL: "https://example.com/", Excerpt: "bakery", RetrievedAt: time.Now().Unix()}, f.actor("unknown-known-classification"))
	if err != nil {
		t.Fatal(err)
	}
	f.company = known
	const discarded = "synthetic-discarded-unknown-payload"
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(
			modelFinding{Field: "company_type", Value: discarded, Label: "unknown", Quote: discarded, SourceURL: "https://must-not-fetch.invalid/" + discarded},
			modelFinding{Field: "email", Value: "guessed@must-not-fetch.invalid", Label: "unknown", Quote: discarded, SourceURL: "https://must-not-fetch.invalid/" + discarded},
			modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: "We operate a bakery and use whipped cream.", SourceURL: "https://example.com/"},
		)}, nil
	}
	input := f.input("research")
	input.URLs = []CompanyURLs{{CompanyID: f.company.Company.ID, URLs: []string{"https://example.com/"}}}
	run, err := f.store.Start(ctx, input, f.p, f.actor("unknown-normalized-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "success", "partial", "failed")
	if done.Status != "success" || done.ErrorCode != "" || done.Budget.UsageUncertain || done.Budget.ReportedTotalTokens != 200 || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("unknown led to rejection, extra fetch/call or lost known usage")
	}
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "unknown" || len(result.Companies[0].Findings) != 3 {
		t.Fatal("missing fields were falsely declared complete or valid fact was lost")
	}
	for _, finding := range result.Companies[0].Findings {
		if finding.Label == "unknown" {
			assertEmptyUnknown(t, finding)
		}
	}
	detail, err := sourcing.NewStore(f.db).GetCompany(ctx, f.company.Company.ID)
	if err != nil || len(detail.Evidence) != 2 || len(detail.Contacts) != 0 || detail.Company.CompanyType != known.Company.CompanyType || detail.Company.Status == "approved" {
		t.Fatal("unknown changed known classification, evidence, contacts or approval")
	}
	for _, entry := range detail.Evidence {
		if entry.Label == "unknown" || strings.Contains(entry.Value+entry.Excerpt+entry.SourceURL, discarded) || strings.Contains(entry.SourceURL, "must-not-fetch.invalid") {
			t.Fatal("discarded unknown became persistent evidence")
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("research sent a contact to the mail list")
	}
	for _, statement := range []string{
		`SELECT data FROM okwhip_sourcing_ai_results WHERE run_id=?`,
		`SELECT data FROM okwhip_sourcing_ai_runs WHERE id=?`,
	} {
		row, err := f.db.GetOne(ctx, statement, run.ID)
		if err != nil || strings.Contains(row["data"].String(), discarded) || strings.Contains(row["data"].String(), "must-not-fetch.invalid") {
			t.Fatal("unknown model content entered result or run storage")
		}
	}
}
