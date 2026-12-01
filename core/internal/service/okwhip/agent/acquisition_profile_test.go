package agent

import (
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
)

// The existing profile names are unchanged; acquisition only appends.
func TestManagementProfileNamesStayStable(t *testing.T) {
	for _, c := range []struct {
		drafts, audit, acquire bool
		want                   string
	}{
		{false, false, false, "production-ssh-readonly"},
		{true, false, false, DraftRemoteProfile},
		{false, true, false, "production-ssh-readonly-with-customer-audit"},
		{true, true, false, "production-ssh-readonly-with-drafts-and-customer-audit"},
		{false, false, true, "production-ssh-readonly-with-acquisition"},
		{true, true, true, "production-ssh-readonly-with-drafts-and-customer-audit-and-acquisition"},
	} {
		if got := managementProfile(c.drafts, c.audit, c.acquire, false); got != c.want {
			t.Fatalf("%+v: %s", c, got)
		}
	}
	for imports, want := range map[bool]string{true: "production-ssh-readonly-with-acquisition-and-import", false: "production-ssh-readonly-with-acquisition"} {
		if got := managementProfile(false, false, true, imports); got != want {
			t.Fatalf("import part: %s", got)
		}
	}
}

// The socket admits acquisition clients only with the flag, the closed list
// and a lifetime of at most one day.
func TestAcquisitionSocketGate(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	scopes := []string{string(authz.SourcingSearchStart), string(authz.SourcingAIStart)}
	identity := func(client string, scopes []string, life int64) Identity {
		return Identity{ClientID: client, CreatedAt: 100, ExpiresAt: 100 + life, Principal: authz.Principal{Channel: "mcp", ClientID: client, Scopes: scopes}}
	}
	t.Setenv(authz.AcquisitionMCPEnv, "false")
	if IsSocketClient("codex-acquire") || SocketTokenAllowed(identity("codex-acquire", scopes, 86400)) {
		t.Fatal("admitted without the opt-in flag")
	}
	t.Setenv(authz.AcquisitionMCPEnv, "true")
	if !IsSocketClient("codex-acquire") || !SocketTokenAllowed(identity("codex-acquire", scopes, 86400)) {
		t.Fatal("valid acquisition token refused")
	}
	for _, bad := range []Identity{
		identity("codex-acquire", scopes, 86401),
		identity("codex-acquire", append(scopes, string(authz.WhatsAppAcquisitionTransfer)), 86400),
		identity("codex-acquire", append(scopes, string(authz.SourcingSearchDiscover)), 86400),
		identity("codex-acquire", append(scopes, string(authz.SuppressionAdd)), 86400),
		identity("codex-remote", scopes, 86400),
	} {
		if SocketTokenAllowed(bad) {
			t.Fatal("socket admitted", bad.ClientID, bad.Principal.Scopes, bad.ExpiresAt-bad.CreatedAt)
		}
	}
}
