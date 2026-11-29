package strictjson

import "testing"

type nestedContract struct {
	Filters struct {
		Terms []struct {
			Term  string `json:"term"`
			Match string `json:"match"`
		} `json:"terms"`
	} `json:"filters"`
	Mapping map[string]int `json:"mapping"`
}

func TestNestedExactContract(t *testing.T) {
	valid := `{"filters":{"terms":[{"term":"bakery","match":"exact"}]},"mapping":{"name":0}}`
	var value nestedContract
	if err := DecodeNested([]byte(valid), &value); err != nil || value.Mapping["name"] != 0 {
		t.Fatalf("valid nested contract refused: %v", err)
	}
	for _, raw := range []string{
		`{"Filters":{"terms":[]}}`,
		`{"filters":{"Terms":[]}}`,
		`{"filters":{"terms":[{"term":"x","Term":"y"}]}}`,
		`{"filters":{"terms":[{"term":"x","term":"y"}]}}`,
		`{"filters":{"terms":[{"term":"x","surprise":true}]}}`,
		`{"filters":{"terms":null}}`,
		`{"filters":{"terms":[null]}}`,
		`{"mapping":{"name":0,"name":1}}`,
		`{"mapping":{"name":null}}`,
		`{"mapping":{"name":1.2}}`,
		`{"mapping":{"name":0}} {}`,
	} {
		if DecodeNested([]byte(raw), &value) == nil {
			t.Fatalf("accepted invalid nested contract: %s", raw)
		}
	}
}
