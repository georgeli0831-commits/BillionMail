package agent

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"testing"
)

func TestMCPSearchNamedLegacyTokensSurviveUpgradeWithoutNewScopes(t *testing.T) {
	for _, client := range []string{"codex-search", "claude-search"} {
		t.Run(client, func(t *testing.T) {
			f := newAgentFixture(t)
			ctx := context.Background()
			for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "BILLIONMAIL_OKWHIP_W1_ENABLED"} {
				t.Setenv(flag, "true")
			}
			legacyScopes := []string{string(authz.WhatsAppMetadata), string(authz.WhatsAppDraftsSave)}
			legacy, err := f.store.Issue(ctx, f.owner, IssueInput{ClientID: "legacy-upgrade", Scopes: legacyScopes, Confirm: true, IdempotencyKey: "legacy-before-upgrade"})
			if err != nil {
				t.Fatal(err)
			}
			// Model a legal row created by the old version, which accepted any
			// matching client name. Do not migrate or expand its saved scopes.
			f.exec(t, `UPDATE okwhip_agent_tokens SET client_id=? WHERE id=?`, client, legacy.ID)
			before, _ := f.db.GetValue(ctx, `SELECT scopes::text FROM okwhip_agent_tokens WHERE id=?`, legacy.ID)
			identity, err := f.store.Authenticate(ctx, legacy.Token)
			if err != nil {
				t.Fatal("legal pre-upgrade same-name legacy token was rejected", err)
			}
			if authz.Authorize(ctx, f.db, identity.Principal, authz.WhatsAppDraftsSave) != nil {
				t.Fatal("same-name legacy token lost its old WA draft permission")
			}
			for _, action := range authz.LocalSearchAgentActions() {
				if _, err = f.store.ReserveCall(ctx, identity, string(action), digest([]byte("synthetic"))); !errors.Is(err, ErrForbidden) {
					t.Fatal("legacy token acquired a new search scope", err)
				}
			}
			if _, err = f.store.Issue(ctx, f.owner, IssueInput{ClientID: client, Scopes: legacyScopes, Confirm: true, IdempotencyKey: "new-legacy-scope-refused"}); !errors.Is(err, ErrInvalid) {
				t.Fatal("new search-client issuance gained legacy scope", err)
			}
			after, _ := f.db.GetValue(ctx, `SELECT scopes::text FROM okwhip_agent_tokens WHERE id=?`, legacy.ID)
			if before.String() != after.String() {
				t.Fatal("legacy token scopes were rewritten")
			}
			f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='["whatsapp_drafts_save","sourcing_search_preview"]'::jsonb WHERE id=?`, legacy.ID)
			if _, err = f.store.Authenticate(ctx, legacy.Token); !errors.Is(err, ErrUnauthorized) {
				t.Fatal("mixed legacy/new token accepted", err)
			}
			if authz.Authorize(ctx, f.db, identity.Principal, authz.WhatsAppDraftsSave) == nil {
				t.Fatal("cached principal bypassed a live invalid scope profile")
			}
		})
	}
}
