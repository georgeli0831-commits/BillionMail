package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/strictjson"
	"encoding/json"
	"testing"
)

func TestWhatsAppTargetIsOptionalAndClosed(t *testing.T) {
	s := ArgumentSchema(AIStartArgs{})
	props := s["properties"].(map[string]any)
	input := props["input"].(map[string]any)
	for _, name := range input["required"].([]string) {
		if name == "target_channel" {
			t.Fatal("legacy JSON now requires target_channel")
		}
	}
	child := input["properties"].(map[string]any)["target_channel"].(map[string]any)
	if child["maxLength"] != 32 {
		t.Fatal("unbounded target")
	}
	raw, _ := json.Marshal(AIStartArgs{})
	var values map[string]any
	_ = json.Unmarshal(raw, &values)
	if _, present := values["input"].(map[string]any)["target_channel"]; present {
		t.Fatal("legacy payload hash changed")
	}
	if strictjson.DecodeNested([]byte(`{"input":{"TargetChannel":"whatsapp"}}`), &AIStartArgs{}) == nil || strictjson.DecodeNested([]byte(`{"input":{"target_channel":null}}`), &AIStartArgs{}) == nil {
		t.Fatal("target aliases/null accepted")
	}
}
