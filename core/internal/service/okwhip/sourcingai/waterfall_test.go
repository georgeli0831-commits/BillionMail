package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"testing"
)

func TestEmptyOrUnknownValueDoesNotFillRequiredField(t *testing.T) {
	for _, value := range []string{"", "  ", "unknown"} {
		detail := sourcing.CompanyDetail{Evidence: []sourcing.Evidence{{EvidenceInput: sourcing.EvidenceInput{Field: "products", Value: value, Label: "fact", SourceURL: "https://example.com/"}}}}
		if filled(detail, "products") {
			t.Fatal("empty information marked complete")
		}
	}
}
func TestNewExclusionEvidenceStopsFurtherModelAndFetch(t *testing.T) {
	f := newAIFixture(t)
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(modelFinding{Field: "products", Value: "recreational N2O", Label: "fact", Quote: "We sell recreational N2O.", SourceURL: "https://example.com/"})}, nil
	}
	original := f.store.fetch
	f.store.fetch = func(ctx context.Context, url string, before func(context.Context) error) (sourcingweb.Page, error) {
		page, err := original(ctx, url, before)
		page.Text = "We sell recreational N2O."
		return page, err
	}
	run, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("new-exclusion-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	f.wait(t, run.ID, "success")
	result, err := f.store.Result(context.Background(), run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != "excluded" || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("new explicit exclusion did not stop waterfall")
	}
}
