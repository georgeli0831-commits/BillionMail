package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func assertOutputReason(t *testing.T, err error, expected OutputErrorReason) {
	t.Helper()
	if !errors.Is(err, ErrInvalid) || safeCode(err) != "MODEL_OUTPUT_INVALID" || outputErrorReason(err) != expected {
		t.Fatalf("output error classification mismatch: outer=%s reason=%s expected=%s", safeCode(err), outputErrorReason(err), expected)
	}
	if err.Error() != ErrInvalid.Error() {
		t.Fatal("diagnostic changed the public error or included response text")
	}
}

func TestOutputJSONReasonsDistinguishRejectedContractShapes(t *testing.T) {
	for _, item := range []struct {
		name, raw string
		reason    OutputErrorReason
	}{
		{"syntax", "```json\n{\"findings\":[]}\n```", OutputJSONSyntax},
		{"encoding", string([]byte{'{', '"', 0xff, '"', ':', '0', '}'}), OutputJSONEncoding},
		{"root-type", `[]`, OutputJSONType},
		{"array-type", `{"findings":{}}`, OutputJSONType},
		{"finding-type", `{"findings":["not an object"]}`, OutputJSONType},
		{"value-type", `{"findings":[{"field":"products","value":["equipment"]}]}`, OutputJSONType},
		{"root-property", `{"Findings":[]}`, OutputJSONField},
		{"nested-property", `{"findings":[{"field":"products","private_synthetic_property":"not recorded"}]}`, OutputJSONField},
		{"root-duplicate", `{"findings":[],"findings":[]}`, OutputJSONDuplicate},
		{"nested-duplicate", `{"findings":[{"field":"products","field":"email"}]}`, OutputJSONDuplicate},
		{"root-null", `null`, OutputJSONNull},
		{"array-null", `{"findings":null}`, OutputJSONNull},
		{"value-null", `{"findings":[{"field":"products","value":null}]}`, OutputJSONNull},
		{"size", strings.Repeat(" ", 64<<10+1), OutputSize},
	} {
		t.Run(item.name, func(t *testing.T) {
			_, err := validateOutput(item.raw, nil)
			assertOutputReason(t, err, item.reason)
		})
	}
}

func TestOutputFindingReasonsKeepEveryEvidenceGateClosed(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "We sell bakery equipment. Email sales@bakery.example.", RetrievedAt: time.Now().Unix()}
	valid := modelFinding{Field: "products", Value: "bakery equipment", Label: "fact", Quote: "We sell bakery equipment.", SourceURL: page.SourceURL}
	for _, item := range []struct {
		name   string
		change func(*modelFinding)
		reason OutputErrorReason
	}{
		{"field", func(v *modelFinding) { v.Field = "send_mail" }, OutputField},
		{"value-bounds", func(v *modelFinding) { v.Value = strings.Repeat("v", 1001) }, OutputValueBounds},
		{"quote-bounds", func(v *modelFinding) { v.Quote = strings.Repeat("q", 1001) }, OutputQuoteBounds},
		{"label", func(v *modelFinding) { v.Label = "verified" }, OutputLabel},
		{"unknown-not-empty", func(v *modelFinding) { v.Label = "unknown" }, OutputUnknownValue},
		{"source-not-seen", func(v *modelFinding) { v.SourceURL = "https://not-seen.example/" }, OutputSource},
		{"quote-empty", func(v *modelFinding) { v.Quote = "" }, OutputQuoteEmpty},
		{"value-empty", func(v *modelFinding) { v.Value = "" }, OutputValueEmpty},
		{"quote-not-verbatim", func(v *modelFinding) { v.Quote = "We supply bakery equipment." }, OutputQuoteNotVerbatim},
		{"fact-not-verbatim", func(v *modelFinding) { v.Value = "many products" }, OutputFactNotVerbatim},
		{"inference-label", func(v *modelFinding) { v.Field = "company_type"; v.Value = "bakery" }, OutputInferenceLabel},
		{"company-type", func(v *modelFinding) {
			v.Field = "company_type"
			v.Value = "wholesale distributor"
			v.Label = "inference"
		}, OutputCompanyType},
		{"entity-role", func(v *modelFinding) { v.Field = "entity_role"; v.Value = "supplier"; v.Label = "inference" }, OutputEntityRole},
		{"email-label", func(v *modelFinding) {
			v.Field = "email"
			v.Value = "sales@bakery.example"
			v.Quote = "Email sales@bakery.example."
			v.Label = "inference"
		}, OutputEmailLabel},
	} {
		t.Run(item.name, func(t *testing.T) {
			candidate := valid
			item.change(&candidate)
			findings, err := validateOutput(outputJSON(candidate), []sourcingweb.Page{page})
			assertOutputReason(t, err, item.reason)
			if len(findings) != 0 {
				t.Fatal("invalid result exposed a finding")
			}
		})
	}
	_, err := validateOutput(outputJSON(valid, valid), []sourcingweb.Page{page})
	assertOutputReason(t, err, OutputDuplicateField)
	_, err = validateOutput(outputJSON(make([]modelFinding, 9)...), nil)
	assertOutputReason(t, err, OutputFindingLimit)
}

func TestOutputContactReasonsDoNotGrantSourceOrPlatformTrust(t *testing.T) {
	for _, item := range []struct {
		name   string
		change func(*modelFinding, *sourcingweb.Page)
		reason OutputErrorReason
	}{
		{"label", func(v *modelFinding, _ *sourcingweb.Page) { v.Label = "inference" }, OutputContactLabel},
		{"quote", func(v *modelFinding, _ *sourcingweb.Page) { v.Value = "+12025550101" }, OutputContactQuote},
		{"site", func(v *modelFinding, p *sourcingweb.Page) {
			p.SourceURL = "https://other.example/"
			v.SourceURL = p.SourceURL
		}, OutputContactSource},
		{"time", func(_ *modelFinding, p *sourcingweb.Page) { p.RetrievedAt = 0 }, OutputContactTime},
		{"value", func(v *modelFinding, p *sourcingweb.Page) {
			v.Value = "2025550100"
			v.Quote = "Phone 2025550100."
			p.Text = v.Quote
		}, OutputContactValue},
	} {
		t.Run(item.name, func(t *testing.T) {
			page := sourcingweb.Page{SourceURL: "https://bakery.example/", Text: "Phone +12025550100.", RetrievedAt: time.Now().Unix()}
			finding := modelFinding{Field: "phone", Value: "+12025550100", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
			item.change(&finding, &page)
			_, err := validateOutputForTarget(outputJSON(finding), []sourcingweb.Page{page}, targetWhatsApp, "bakery.example")
			assertOutputReason(t, err, item.reason)
		})
	}
}

func TestOutputWireReasonsPreserveKnownUsageAndSingleCall(t *testing.T) {
	for _, item := range []struct {
		name, choices string
		reason        OutputErrorReason
	}{
		{"choices", `[]`, OutputResponseChoices},
		{"finish", `[{"finish_reason":"content_filter","message":{"role":"assistant","content":""}}]`, OutputResponseFinish},
		{"tools", `[{"finish_reason":"stop","message":{"role":"assistant","content":"","tool_calls":[{"id":"synthetic","type":"function","function":{"name":"not_allowed","arguments":"{}"}}]}}]`, OutputResponseTools},
		{"size", `[{"finish_reason":"stop","message":{"role":"assistant","content":` + string(mustOutputJSON(t, strings.Repeat("s", 64<<10+1))) + `}}]`, OutputSize},
	} {
		t.Run(item.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				body := `{"choices":` + item.choices + `,"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			response, err := callWithClient(context.Background(), modelConfig{Supplier: "deepseek", Model: "synthetic", BaseURL: "https://model.example/v1"}, modelRequest{MaxOutput: 4096}, client)
			assertOutputReason(t, err, item.reason)
			if calls != 1 || response.Total != 15 || response.Content != "" {
				t.Fatal("invalid output retried, lost usage or exposed content")
			}
		})
	}
}

func mustOutputJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("synthetic JSON encoding failed")
	}
	return raw
}

func TestOutputReasonSerializationCannotCarryPrivateValues(t *testing.T) {
	private := "synthetic-private-provider-reply"
	unsafe := OutputErrorReason(private)
	if raw := mustOutputJSON(t, CompanyResult{ErrorCode: "MODEL_OUTPUT_INVALID", OutputErrorReason: unsafe}); strings.Contains(string(raw), private) {
		t.Fatal("unknown diagnostic code escaped the enum")
	}
	var reason OutputErrorReason
	if json.Unmarshal(mustOutputJSON(t, private), &reason) != nil || reason != "" {
		t.Fatal("unknown stored enum was not safely ignored")
	}
	if got := outputErrorReason(invalidOutput(unsafe)); got != OutputJSONContract {
		t.Fatal("unsafe error construction escaped the enum")
	}
	if json.Unmarshal(mustOutputJSON(t, string(OutputQuoteNotVerbatim)), &reason) != nil || reason != OutputQuoteNotVerbatim {
		t.Fatal("known diagnostic code did not round-trip")
	}
}
