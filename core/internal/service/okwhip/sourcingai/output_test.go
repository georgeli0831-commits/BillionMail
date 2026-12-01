package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"encoding/json"
	"strings"
	"testing"
)

func outputJSON(findings ...modelFinding) string {
	raw, _ := json.Marshal(modelOutput{Findings: findings})
	return string(raw)
}
func TestModelOutputRequiresExactQuoteAndClosedFields(t *testing.T) {
	pages := []sourcingweb.Page{{SourceURL: "https://bakery.example/contact", Text: "We supply bakery equipment. Email Sales@bakery.example for our catalogue.", RetrievedAt: 100}}
	valid := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: "We supply bakery equipment.", SourceURL: pages[0].SourceURL}
	if result, err := validateOutput(outputJSON(valid), pages); err != nil || len(result) != 1 {
		t.Fatal("valid literal output rejected")
	}
	for _, change := range []func(*modelFinding){
		func(v *modelFinding) { v.Quote = "We import cream chargers." },
		func(v *modelFinding) { v.SourceURL = "https://outside.example/" },
		func(v *modelFinding) { v.Value = "made up product" },
		func(v *modelFinding) { v.Field = "send_mail" },
		func(v *modelFinding) { v.Label = "verified" },
		func(v *modelFinding) { v.Field = "company_type"; v.Value = "bakery" },
	} {
		candidate := valid
		change(&candidate)
		if _, err := validateOutput(outputJSON(candidate), pages); err == nil {
			t.Fatal("accepted unsupported or unquoted output")
		}
	}
	for _, raw := range []string{`{"Findings":[]}`, `{"findings":null}`, `{"findings":[],"send":true}`, `{"findings":[],"findings":[]}`} {
		if _, err := validateOutput(raw, pages); err == nil {
			t.Fatal("non-exact output accepted")
		}
	}
}
func TestUnknownAndInferredClassificationsStayDistinct(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: "We distribute supplies to cafes.", RetrievedAt: 100}
	finding := modelFinding{Field: "company_type", Value: "foodservice_supplier", Label: "inference", Quote: page.Text, SourceURL: page.SourceURL}
	if _, err := validateOutput(outputJSON(finding, modelFinding{Field: "email", Label: "unknown"}), []sourcingweb.Page{page}); err != nil {
		t.Fatal("cited inference or unknown rejected")
	}
	if companySite("https://example.com.attacker.invalid/contact", "example.com") || !companySite("https://www.example.com/contact", "example.com") {
		t.Fatal("company email source boundary")
	}
}
func TestPromptConservativeReservationAndUTF8(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: strings.Repeat("企业原文", 10000)}
	request, used, err := fitPrompt(modelConfig{MaxOutput: 2048}, "Synthetic", []sourcingweb.Page{page}, Budget{MaxTokens: 6000})
	if err != nil {
		t.Fatal("bounded prompt failed", err)
	}
	raw, _ := json.Marshal(request.Messages)
	if len(raw)+request.MaxOutput+1024 > 6000 || len(used[0].Text) >= len(page.Text) {
		t.Fatal("reservation or truncation not applied")
	}
	if _, _, err := fitPrompt(modelConfig{MaxOutput: 1024}, "x", []sourcingweb.Page{page}, Budget{MaxTokens: 100}); err == nil {
		t.Fatal("impossible budget accepted")
	}
}

func TestRepeatedPagesKeepOneFindingPerField(t *testing.T) {
	values := []Finding{}
	for page := 0; page < 3; page++ {
		for _, field := range []string{"company_type", "entity_role", "industry", "products", "email", "food_fit_reason", "purchase_signal_reason"} {
			values = mergeFinding(values, Finding{Field: field, Label: "unknown"})
		}
	}
	if len(values) != 7 {
		t.Fatal("repeated pages grew the result without bound")
	}
	values = mergeFinding(values, Finding{Field: "email", Label: "fact", Value: "public@example.com"})
	values = mergeFinding(values, Finding{Field: "email", Label: "unknown"})
	for _, value := range values {
		if value.Field == "email" && value.Label != "fact" {
			t.Fatal("later unknown overwrote a discovery")
		}
	}
}

func TestResearchPromptPublishesTheValidatedClassificationContract(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: "We distribute supplies to cafes.", RetrievedAt: 100}
	request := modelPrompt("Example", []sourcingweb.Page{page}, 4096)
	instructions := request.Messages[0].Content
	for _, item := range []struct{ field, value string }{
		{"company_type", "importer"}, {"company_type", "distributor_wholesale"},
		{"company_type", "foodservice_supplier"}, {"company_type", "bakery"},
		{"company_type", "cafe"}, {"company_type", "restaurant_group"},
		{"company_type", "dairy_dessert"}, {"company_type", "other_food"},
		{"entity_role", "buyer"}, {"entity_role", "forwarder"}, {"entity_role", "broker"},
	} {
		if !strings.Contains(instructions, item.value) {
			t.Fatal("model cannot see a valid coded classification", item)
		}
		finding := modelFinding{Field: item.field, Value: item.value, Label: "inference", Quote: page.Text, SourceURL: page.SourceURL}
		if _, err := validateOutput(outputJSON(finding), []sourcingweb.Page{page}); err != nil {
			t.Fatal("published classification contract and validator differ", item, err)
		}
	}
	if !strings.Contains(instructions, "food_fit_reason and purchase_signal_reason use label inference") || !strings.Contains(instructions, "at most one finding per field") {
		t.Fatal("label and cardinality contract missing")
	}
	invalid := modelFinding{Field: "company_type", Value: "wholesale distributor", Label: "inference", Quote: page.Text, SourceURL: page.SourceURL}
	if _, err := validateOutput(outputJSON(invalid), []sourcingweb.Page{page}); err == nil {
		t.Fatal("natural-language category was silently accepted")
	}
}
