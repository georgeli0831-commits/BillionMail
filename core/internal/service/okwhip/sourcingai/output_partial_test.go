package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMixedOutputKeepsOnlyStrictValidFindingsWithClosedWarnings(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment.", RetrievedAt: time.Now().Unix()}
	valid := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	for _, item := range []struct {
		bad    modelFinding
		reason OutputErrorReason
	}{
		{modelFinding{Field: "industry", Value: "synthetic private summary", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}, OutputFactNotVerbatim},
		{modelFinding{Field: "industry", Value: "equipment", Label: "fact", Quote: "Invented quotation", SourceURL: page.SourceURL}, OutputQuoteNotVerbatim},
		{modelFinding{Field: "industry", Value: "equipment", Label: "fact", Quote: page.Text, SourceURL: "https://not-seen.invalid/"}, OutputSource},
	} {
		result, err := validateOutputDetailedForTarget(outputJSON(valid, item.bad), []sourcingweb.Page{page}, "", "bakery.example")
		if err != nil || len(result.Findings) != 1 || result.Findings[0].Field != "products" || result.Findings[0].Label != "fact" || len(result.Warnings) != 1 || result.Warnings[0] != (OutputWarning{Field: "industry", Reason: item.reason}) {
			t.Fatal("mixed semantic output lost valid fact or accepted rejected item")
		}
		raw, _ := json.Marshal(result.Warnings)
		if strings.Contains(string(raw), item.bad.Value) || strings.Contains(string(raw), item.bad.Quote) || strings.Contains(string(raw), item.bad.SourceURL) {
			t.Fatal("warning retained discarded model content")
		}
		empty, err := validateOutputDetailedForTarget(outputJSON(item.bad), []sourcingweb.Page{page}, "", "bakery.example")
		if !errors.Is(err, ErrInvalid) || len(empty.Findings) != 0 || len(empty.Warnings) != 1 {
			t.Fatal("all invalid output was treated as partial success")
		}
	}
}

func TestGlobalOutputGuardsNeverReturnPartialFindings(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment.", RetrievedAt: time.Now().Unix()}
	valid := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	semanticBad := modelFinding{Field: "industry", Value: "summary", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	for _, item := range []struct {
		bad    modelFinding
		reason OutputErrorReason
	}{
		{modelFinding{Field: "send_mail", Label: "unknown"}, OutputField},
		{valid, OutputDuplicateField},
		{modelFinding{Field: "email", Value: strings.Repeat("v", 1001), Label: "fact"}, OutputValueBounds},
		{modelFinding{Field: "email", Label: "verified"}, OutputLabel},
		{modelFinding{Field: "phone", Label: "unknown"}, OutputContactLabel},
		{modelFinding{Field: "company_type", Value: "retailer", Label: "inference", Quote: page.Text, SourceURL: page.SourceURL}, OutputCompanyType},
		{modelFinding{Field: "entity_role", Value: "reseller", Label: "inference", Quote: page.Text, SourceURL: page.SourceURL}, OutputEntityRole},
	} {
		result, err := validateOutputDetailedForTarget(outputJSON(valid, semanticBad, item.bad), []sourcingweb.Page{page}, targetWhatsApp, "bakery.example")
		assertOutputReason(t, err, item.reason)
		if len(result.Findings) != 0 || len(result.Warnings) != 0 {
			t.Fatal("global guard exposed a partial result")
		}
	}
}

func TestInvalidContactIsDiscardedWholeWithoutGuessingOrDowngrading(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment. Email sales@bakery.example.", RetrievedAt: time.Now().Unix()}
	valid := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: "We sell bakery equipment.", SourceURL: page.SourceURL}
	badEmail := modelFinding{Field: "email", Value: "guessed@bakery.example", Label: "fact", Quote: "Email sales@bakery.example.", SourceURL: page.SourceURL}
	result, err := validateOutputDetailedForTarget(outputJSON(valid, badEmail), []sourcingweb.Page{page}, "", "bakery.example")
	if err != nil || len(result.Findings) != 1 || len(result.Warnings) != 1 || result.Warnings[0].Field != "email" {
		t.Fatal("invalid email survived or prevented valid product evidence")
	}
	for _, field := range []string{"phone", "whatsapp_url"} {
		badContact := modelFinding{Field: field, Value: "not published", Label: "fact", Quote: "not in the supplied page", SourceURL: page.SourceURL}
		result, err := validateOutputDetailedForTarget(outputJSON(valid, badContact), []sourcingweb.Page{page}, targetWhatsApp, "bakery.example")
		if err != nil || len(result.Findings) != 1 || result.Findings[0].Field != "products" || len(result.Warnings) != 1 {
			t.Fatal("bad contact was accepted, downgraded or lost the valid product fact")
		}
	}
}

func TestWarningSerializationAndMergeAreClosedAndBounded(t *testing.T) {
	private := "synthetic-private-model-field"
	raw, _ := json.Marshal(OutputWarning{Field: OutputWarningField(private), Reason: OutputErrorReason(private)})
	if strings.Contains(string(raw), private) {
		t.Fatal("warning enum exposed unknown field or reason text")
	}
	values := []OutputWarning{{Field: "products", Reason: OutputFactNotVerbatim}, {Field: OutputWarningField(private), Reason: OutputFactNotVerbatim}, {Field: "products", Reason: OutputCompanyType}}
	merged := mergeOutputWarnings(nil, values)
	merged = mergeOutputWarnings(merged, values)
	if len(merged) != 1 {
		t.Fatal("warning merge accepted non-whitelisted or duplicate entries")
	}
}

func TestPartialModelOutputPersistsValidEvidenceAndWarningWithoutRetry(t *testing.T) {
	f := newAIFixture(t)
	const discarded = "guessed-private-model@bakery.example"
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(
			modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: "We operate a bakery and use whipped cream.", SourceURL: "https://example.com/"},
			modelFinding{Field: "email", Value: discarded, Label: "fact", Quote: "Email sales@example.com.", SourceURL: "https://example.com/"})}, nil
	}
	input := f.input("research")
	input.URLs = []CompanyURLs{{CompanyID: f.company.Company.ID, URLs: []string{"https://example.com/"}}}
	run, err := f.store.Start(context.Background(), input, f.p, f.actor("partial-model-output"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "success", "partial", "failed")
	if done.Status != "partial" || done.ErrorCode != modelOutputPartial || done.OutputErrorReason != OutputFactNotVerbatim || done.Budget.UsageUncertain || done.Budget.ReportedTotalTokens != 200 || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("mixed output was presented as full success, retried or lost known usage")
	}
	result, err := f.store.Result(context.Background(), run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "partial" || len(result.Companies[0].Findings) != 1 || len(result.Companies[0].OutputWarnings) != 1 {
		t.Fatal("partial result or warning was not persisted")
	}
	detail, err := sourcing.NewStore(f.db).GetCompany(context.Background(), f.company.Company.ID)
	if err != nil || len(detail.Evidence) != 1 || detail.Evidence[0].Field != "products" || detail.Evidence[0].Label != "fact" || len(detail.Contacts) != 0 || detail.Company.Status == "approved" || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("bad contact wrote evidence, contact, approval or mail data")
	}
	for _, statement := range []string{`SELECT data FROM okwhip_sourcing_ai_results WHERE run_id=?`, `SELECT data FROM okwhip_sourcing_ai_runs WHERE id=?`} {
		row, err := f.db.GetOne(context.Background(), statement, run.ID)
		if err != nil || strings.Contains(row["data"].String(), discarded) {
			t.Fatal("discarded item entered persisted output")
		}
	}
}

func TestEmptyOrOnlyUnknownModelOutputNeverMarksBusinessSuccess(t *testing.T) {
	for _, onlyUnknown := range []bool{false, true} {
		t.Run(string(mustOutputJSON(t, onlyUnknown)), func(t *testing.T) {
			f := newAIFixture(t)
			f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
				f.modelCalls.Add(1)
				content := `{"findings":[]}`
				if onlyUnknown {
					content = outputJSON(modelFinding{Field: "products", Label: "unknown"})
				}
				return modelResponse{Input: 100, Output: 100, Total: 200, Content: content}, nil
			}
			input := f.input("research")
			input.URLs = []CompanyURLs{{CompanyID: f.company.Company.ID, URLs: []string{"https://example.com/"}}}
			run, err := f.store.Start(context.Background(), input, f.p, f.actor("empty-model-output"))
			if err != nil {
				t.Fatal(err)
			}
			f.startRuntime(t)
			done := f.wait(t, run.ID, "success", "partial", "failed")
			result, err := f.store.Result(context.Background(), run.ID, f.p)
			if done.Status != "partial" || done.ErrorCode != modelNoUsableFindings || err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "unknown" || f.modelCalls.Load() != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
				t.Fatal("empty/unknown output became business success or created evidence/contact")
			}
		})
	}
}
