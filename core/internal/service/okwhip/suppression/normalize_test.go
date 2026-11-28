package suppression

import (
	"context"
	"errors"
	"testing"
)

func TestU1NormalizeLookupKeys(t *testing.T) {
	for _, test := range []struct{ kind, value, want string }{
		{"email", "  Sales@EXAMPLE.Invalid  ", "sales@example.invalid"},
		{"domain", "  BÜCHER.Example  ", "xn--bcher-kva.example"},
		{"email", "Sales@BÜCHER.Example", "sales@xn--bcher-kva.example"},
	} {
		key, err := Normalize(test.kind, test.value)
		if err != nil || key != test.want {
			t.Fatalf("Normalize(%q,%q)=%q,%v; want %q", test.kind, test.value, key, err, test.want)
		}
	}
	for _, test := range []struct{ kind, value string }{
		{"bad", "example.invalid"}, {"domain", "example..invalid"}, {"domain", "-bad.invalid"},
		{"domain", "example.invalid/path"}, {"domain", "*.example.invalid"},
		{"email", "Display <test@example.invalid>"}, {"email", "user@bad domain.invalid"},
		{"email", "用户@example.invalid"}, {"email", "bad@example.invalid\r\nBcc:other@example.invalid"},
	} {
		if _, err := Normalize(test.kind, test.value); err == nil {
			t.Fatalf("accepted invalid lookup %+v", test)
		}
	}
}

func TestU1OffAndConfiguration(t *testing.T) {
	for _, flag := range []string{"", "false", "1", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", flag)
		t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
		if Enabled() || ValidateConfig() != nil || AcquireTx(context.Background(), nil) != nil || CheckTx(context.Background(), nil, "invalid") != nil || Check(context.Background(), nil, "invalid") != nil {
			t.Fatalf("off flag %q performed policy work", flag)
		}
		if blocked, err := GuardTx(context.Background(), nil, []string{"invalid"}); err != nil || len(blocked) != 0 {
			t.Fatal("off batch used database", err)
		}
		if _, err := NewStore(nil).Add(context.Background(), Input{}, Actor{}); !errors.Is(err, ErrDisabled) {
			t.Fatal("off mutation did not reject", err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	if ValidateConfig() == nil {
		t.Fatal("U1 without BM4 was allowed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	if ValidateConfig() != nil || !Enabled() {
		t.Fatal("valid opt-in configuration rejected")
	}
	var lookup *LookupError
	if err := Check(context.Background(), nil, "any@example.invalid"); !errors.As(err, &lookup) {
		t.Fatal("missing database was not retryable", err)
	}
}
