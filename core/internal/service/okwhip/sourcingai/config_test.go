package sourcingai

import (
	"context"
	"errors"
	"testing"
)

func TestDefaultOffAndInvalidSupplierNeverUseNetwork(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", value)
		if Enabled() || ValidateConfig() != nil {
			t.Fatal("nonliteral flag enabled")
		}
		if _, err := NewStore(nil).Metadata(context.Background()); !errors.Is(err, ErrDisabled) {
			t.Fatal("disabled metadata touched dependencies")
		}
	}
	for _, value := range []string{"../openai", "openai/../../other", "", "openai\x00"} {
		if _, err := readModel(value, "model"); !errors.Is(err, ErrInvalid) {
			t.Fatal("unsafe supplier path accepted")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	if ValidateConfig() == nil {
		t.Fatal("missing dependency accepted")
	}
}
