package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/strictjson"
	"testing"
)

func TestAIArgumentsClosedAndBounded(t *testing.T) {
	for _, raw := range []string{`null`, `{"input":null}`, `{"input":{"Mode":"screen"}}`, `{"input":{"mode":"screen","mode":"research"}}`, `{"input":{"actor":"ui:1"}}`} {
		var args AIStartArgs
		if strictjson.DecodeNested([]byte(raw), &args) == nil {
			t.Fatal("untrusted AI argument accepted", raw)
		}
	}
	schema := ArgumentSchema(AIStartArgs{})
	properties := schema["properties"].(map[string]any)
	input := properties["input"].(map[string]any)
	fields := input["properties"].(map[string]any)
	urls := fields["urls"].(map[string]any)["items"].(map[string]any)
	if schema["additionalProperties"] != false || input["additionalProperties"] != false || urls["additionalProperties"] != false || fields["filters"].(map[string]any)["additionalProperties"] != false {
		t.Fatal("AI nested wire schema is open")
	}
	if fields["company_ids"].(map[string]any)["maxItems"] != 50 || fields["company_ids"].(map[string]any)["uniqueItems"] != true || properties["idempotency_key"].(map[string]any)["maxLength"] != 128 {
		t.Fatal("AI bounds differ from shared service")
	}
	for _, action := range authz.AIAgentActions() {
		if ReadOnly(action) == (action == authz.SourcingAIStart || action == authz.SourcingAICancel) {
			t.Fatal("AI mutation audit classification is wrong")
		}
	}
}
