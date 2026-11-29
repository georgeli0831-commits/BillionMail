package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTargetOptionalWireAndFocusedRequiredCacheContext(t *testing.T) {
	input := StartInput{}
	raw, _ := json.Marshal(input)
	if strings.Contains(string(raw), "target_channel") {
		t.Fatal("legacy request/hash gained an empty target field")
	}
	j := job{Input: input, Strategy: sourcing.Strategy{ID: 1, Version: 1}}
	legacy := cacheContext(j)
	j.Input.TargetChannel = targetWhatsApp
	if legacy == cacheContext(j) || !reflect.DeepEqual(requiredFields(j), []string{"company_type", "entity_role", "products", "whatsapp_url", "phone"}) {
		t.Fatal("focused cache reused email completion context")
	}
	runRaw, _ := json.Marshal(Run{})
	if strings.Contains(string(runRaw), "target_channel") {
		t.Fatal("legacy run wire changed")
	}
}

func TestFocusedOutputContactsAreVerbatimCompanyFactsOnly(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/contact", RetrievedAt: time.Now().Unix(), Text: "Phone +1 (202) 555-0100. WhatsApp https://wa.me/12025550100?text=Hello"}
	phone := modelFinding{Field: "phone", Value: "+1 (202) 555-0100", Label: "fact", Quote: "Phone +1 (202) 555-0100.", SourceURL: page.SourceURL}
	link := modelFinding{Field: "whatsapp_url", Value: "https://wa.me/12025550100?text=Hello", Label: "fact", Quote: "WhatsApp https://wa.me/12025550100?text=Hello", SourceURL: page.SourceURL}
	if _, err := validateOutputForTarget(outputJSON(phone, link), []sourcingweb.Page{page}, targetWhatsApp, "example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := validateOutput(outputJSON(phone), []sourcingweb.Page{page}); err == nil {
		t.Fatal("legacy output accepted a focused-only contact field")
	}
	for _, change := range []func(*modelFinding, *sourcingweb.Page){
		func(f *modelFinding, p *sourcingweb.Page) { f.Label = "inference" },
		func(f *modelFinding, p *sourcingweb.Page) {
			f.Label = "unknown"
			f.Value = ""
			f.Quote = ""
			f.SourceURL = ""
		},
		func(f *modelFinding, p *sourcingweb.Page) {
			f.Value = "2025550100"
			f.Quote = f.Value
			p.Text = f.Value
		},
		func(f *modelFinding, p *sourcingweb.Page) {
			f.SourceURL = "https://directory.example/contact"
			p.SourceURL = f.SourceURL
		},
		func(f *modelFinding, p *sourcingweb.Page) {
			f.SourceURL = "http://example.com/contact"
			p.SourceURL = f.SourceURL
		},
		func(f *modelFinding, p *sourcingweb.Page) { p.RetrievedAt = 0 },
		func(f *modelFinding, p *sourcingweb.Page) { f.Quote = "fabricated" },
	} {
		f, p := phone, page
		change(&f, &p)
		if _, err := validateOutputForTarget(outputJSON(f), []sourcingweb.Page{p}, targetWhatsApp, "example.com"); err == nil {
			t.Fatal("unverifiable focused contact accepted")
		}
	}
	bad := link
	bad.Value = "https://wa.me/12025550101"
	if _, err := validateOutputForTarget(outputJSON(bad), []sourcingweb.Page{page}, targetWhatsApp, "example.com"); err == nil {
		t.Fatal("constructed different WhatsApp number accepted")
	}
}

func TestFocusedCompletionReusesExplicitLinkPhoneWithoutEmailStop(t *testing.T) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{ID: 1, StrategyID: 1}, Evidence: []sourcing.Evidence{}}
	j := job{Input: StartInput{TargetChannel: targetWhatsApp}, Strategy: sourcing.Strategy{Config: sourcing.StrategyConfig{RequiredFields: []string{"email"}}}}
	detail.Contacts = []sourcing.Contact{{ContactInput: sourcing.ContactInput{Email: "synthetic@example.com", EmailSourceURL: "https://example.com/contact"}}}
	if complete(detail, j) {
		t.Fatal("existing email prematurely completed WhatsApp research")
	}
	for n, field := range []string{"company_type", "entity_role", "products", "whatsapp_url"} {
		value := "known"
		if field == "whatsapp_url" {
			value = "https://wa.me/12025550100"
		}
		detail.Evidence = append(detail.Evidence, sourcing.Evidence{ID: int64(n + 1), CompanyID: 1, EvidenceInput: sourcing.EvidenceInput{Field: field, Value: value, Label: "fact", SourceURL: "https://example.com/contact", Excerpt: value, RetrievedAt: time.Now().Unix()}})
	}
	if !complete(detail, j) || !targetFilled(detail, "phone") {
		t.Fatal("explicit link did not provide its recorded international phone")
	}
	request := modelPromptForTarget("Synthetic company", nil, 1024, targetWhatsApp)
	if !strings.Contains(request.Messages[0].Content, "whatsapp_url") || !strings.Contains(request.Messages[0].Content, "never construct") {
		t.Fatal("focused model prompt omitted contact constraints")
	}
}
