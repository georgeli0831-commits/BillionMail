package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/strictjson"
	"testing"
)

func TestSearchArgumentsAreClosedAndBounded(t *testing.T) {
	for _, input := range []string{`{"run_id":null}`, `{"Run_id":"a"}`, `{"run_id":"a","run_id":"b"}`, `{"run_id":"a","actor":"ui:1"}`} {
		var args SearchGetArgs
		if strictjson.DecodeNested([]byte(input), &args) == nil {
			t.Fatal("untrusted search argument accepted")
		}
	}
	for _, input := range []string{`null`, `{"api_key":"untrusted"}`} {
		var args EmptyArgs
		if strictjson.DecodeNested([]byte(input), &args) == nil {
			t.Fatal("provider status accepted caller configuration")
		}
	}
	schema := ArgumentSchema(SearchStartArgs{})
	properties := schema["properties"].(map[string]any)
	filters := properties["filters"].(map[string]any)
	if schema["additionalProperties"] != false || filters["additionalProperties"] != false {
		t.Fatal("search schema is open")
	}
	if properties["limit"].(map[string]any)["maximum"] != 50 || properties["idempotency_key"].(map[string]any)["maxLength"] != 128 {
		t.Fatal("search bounds differ from shared service")
	}
	for _, action := range authz.SearchAgentActions() {
		if ReadOnly(action) == (action == authz.SourcingSearchStart || action == authz.SourcingSearchDiscover) {
			t.Fatal("search mutation audit classification is wrong")
		}
	}
	discover := ArgumentSchema(SearchDiscoverArgs{})["properties"].(map[string]any)["input"].(map[string]any)
	fields := discover["properties"].(map[string]any)
	if fields["query"].(map[string]any)["maxLength"] != 600 || fields["count"].(map[string]any)["maximum"] != 20 || fields["offset"].(map[string]any)["maximum"] != 9 || discover["additionalProperties"] != false {
		t.Fatal("discovery catalog bounds differ from provider contract")
	}
}
