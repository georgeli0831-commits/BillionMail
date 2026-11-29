package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"testing"
)

func TestDisabledAndUntrustedAdaptersFailBeforeDatabase(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	_, _, err := Execute(context.Background(), nil, authz.Principal{}, authz.SourcingCompaniesList, []byte(`{}`), nil)
	if !errors.Is(err, sourcing.ErrDisabled) {
		t.Fatal("disabled feature touched dependency")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	_, _, err = Execute(context.Background(), nil, authz.Principal{Channel: "mcp", AccountID: 1}, authz.SourcingCompaniesApprove, []byte(`{}`), nil)
	if !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("untrusted owner action allowed")
	}
}
