package okwhip_agent_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/agent"
)

func decodeOwnerData(t *testing.T, reply ownerResponse, target interface{}) {
	t.Helper()
	if !reply.Success || reply.Code != 0 || json.Unmarshal(reply.Data, target) != nil {
		t.Fatalf("owner operation data unavailable: code=%d success=%t", reply.Code, reply.Success)
	}
}

type ownerList struct {
	Clients         []agent.TokenMetadata `json:"clients"`
	AvailableScopes []string              `json:"available_scopes"`
	AgentAddress    string                `json:"agent_address"`
}

func (f *ownerFixture) list(t *testing.T) ownerList {
	t.Helper()
	status, reply, headers := f.request(t, "GET", "clients", "admin", "", nil)
	if status != 200 || headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("owner list cache/HTTP boundary", status)
	}
	if strings.Contains(string(reply.Data), "bmcp_") || strings.Contains(string(reply.Data), `"verifier"`) {
		t.Fatal("owner list leaked bearer or verifier")
	}
	var result ownerList
	decodeOwnerData(t, reply, &result)
	return result
}
func findOwnerClient(t *testing.T, list ownerList, id int64) agent.TokenMetadata {
	t.Helper()
	for _, meta := range list.Clients {
		if meta.ID == id {
			return meta
		}
	}
	t.Fatal("issued client metadata missing")
	return agent.TokenMetadata{}
}

func TestUMOwnerHTTPFirstTokenOnlyReplayMetadataAndLiveRevoke(t *testing.T) {
	f := newOwnerFixture(t, true)
	ctx := context.Background()
	before := f.counts(t)
	input := issueInput("codex-http", "fixture-owner-http-once")
	status, reply, headers := f.request(t, "POST", "issue", "admin", bodyJSON(t, input), nil)
	if status != 200 || headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("one-time token cache/HTTP boundary", status)
	}
	var issued agent.IssuedToken
	decodeOwnerData(t, reply, &issued)
	if !issued.Created || issued.ID <= 0 || !strings.HasPrefix(issued.Token, "bmcp_") || len(issued.Token) != 48 {
		t.Fatal("first response omitted one-time nonce")
	}
	afterIssue := f.counts(t)
	want := before
	want.accounts++
	want.tokens++
	want.ownerAudit++
	want.bindings++
	if afterIssue != want {
		t.Fatal("first issue account/token/audit count")
	}
	status, replay, _ := f.request(t, "POST", "issue", "admin", bodyJSON(t, input), nil)
	if status != 200 {
		t.Fatal("owner retry HTTP", status)
	}
	var repeated agent.IssuedToken
	decodeOwnerData(t, replay, &repeated)
	var fields map[string]json.RawMessage
	if json.Unmarshal(replay.Data, &fields) != nil {
		t.Fatal("owner replay shape")
	}
	if _, present := fields["token"]; present || repeated.Created || repeated.Token != "" || repeated.ID != issued.ID || repeated.AccountID != issued.AccountID {
		t.Fatal("owner retry exposed nonce or changed identity")
	}
	if f.counts(t) != afterIssue {
		t.Fatal("owner retry duplicated account/token/audit")
	}
	changed := input
	changed.ClientID = "different-client"
	_, conflict, _ := f.request(t, "POST", "issue", "admin", bodyJSON(t, changed), nil)
	if conflict.Success || conflict.Code != 1003 || f.counts(t) != afterIssue {
		t.Fatal("owner key conflict changed state", conflict.Code)
	}
	list := f.list(t)
	wantScopes := []string{"suppression_check", "suppression_add", "get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"}
	if !reflect.DeepEqual(list.AvailableScopes, wantScopes) || list.AgentAddress != "127.0.0.1:18951" {
		t.Fatal("owner scope/address metadata")
	}
	if findOwnerClient(t, list, issued.ID).LastUsedAt != 0 {
		t.Fatal("issuance was presented as a successful client call")
	}
	identity, err := f.store.Authenticate(ctx, issued.Token)
	if err != nil {
		t.Fatal("issued token cannot authenticate")
	}
	hash := sha256.Sum256([]byte(`{"synthetic":true}`))
	inputHash := hex.EncodeToString(hash[:])
	call, err := f.store.ReserveCall(ctx, identity, "suppression_check", inputHash)
	if err != nil {
		t.Fatal("synthetic audit reservation failed")
	}
	if findOwnerClient(t, f.list(t), issued.ID).LastUsedAt != 0 {
		t.Fatal("started call counted as successful activity")
	}
	if err := f.store.FailCall(ctx, call, "INVALID_ARGUMENT"); err != nil {
		t.Fatal("synthetic call failure audit failed")
	}
	if findOwnerClient(t, f.list(t), issued.ID).LastUsedAt != 0 {
		t.Fatal("failed call counted as successful activity")
	}
	call, err = f.store.ReserveCall(ctx, identity, "suppression_check", inputHash)
	if err != nil {
		t.Fatal("synthetic successful call reservation failed")
	}
	if err := f.store.CompleteRead(ctx, call, "summary:fixture"); err != nil {
		t.Fatal("synthetic successful call audit failed")
	}
	if findOwnerClient(t, f.list(t), issued.ID).LastUsedAt <= 0 {
		t.Fatal("successful call missing from activity metadata")
	}
	beforeRevoke := f.counts(t)
	revoke := agent.RevokeInput{ID: issued.ID, Confirm: false, IdempotencyKey: "fixture-owner-http-revoke"}
	_, refused, _ := f.request(t, "POST", "revoke", "admin", bodyJSON(t, revoke), nil)
	if refused.Success || refused.Code != 1003 || f.counts(t) != beforeRevoke {
		t.Fatal("unconfirmed revoke changed state", refused.Code)
	}
	revoke.Confirm = true
	status, revoked, revokeHeaders := f.request(t, "POST", "revoke", "admin", bodyJSON(t, revoke), nil)
	if status != 200 || !revoked.Success || revokeHeaders.Get("Cache-Control") != "no-store" {
		t.Fatal("explicit revoke failed", status, revoked.Code)
	}
	var result agent.RevokeResult
	decodeOwnerData(t, revoked, &result)
	if result.ID != issued.ID || !result.Revoked {
		t.Fatal("wrong revoke result")
	}
	if _, err := f.store.Authenticate(ctx, issued.Token); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatal("HTTP revoke did not immediately revoke token")
	}
	afterRevoke := f.counts(t)
	want = beforeRevoke
	want.ownerAudit++
	if afterRevoke != want {
		t.Fatal("revoke mutated account/token or audit count")
	}
	_, retry, _ := f.request(t, "POST", "revoke", "admin", bodyJSON(t, revoke), nil)
	if !retry.Success || !bytes.Equal(revoked.Data, retry.Data) || f.counts(t) != afterRevoke {
		t.Fatal("revoke retry changed state")
	}
	if findOwnerClient(t, f.list(t), issued.ID).RevokedAt <= 0 {
		t.Fatal("revoked status missing from metadata")
	}
}

func TestUMOwnerHTTPAuditFailureNeverExposesTokenOrPartialState(t *testing.T) {
	f := newOwnerFixture(t, true)
	before := f.counts(t)
	input := issueInput("fault-http", "fixture-owner-http-fault")
	f.exec(t, `ALTER TABLE okwhip_agent_owner_audit RENAME TO owner_audit_offline`)
	_, reply, _ := f.request(t, "POST", "issue", "admin", bodyJSON(t, input), nil)
	if reply.Success || reply.Code != 1005 || strings.Contains(string(reply.Data), "bmcp_") {
		t.Fatal("audit-failed issue reported success or exposed nonce", reply.Code)
	}
	f.exec(t, `ALTER TABLE owner_audit_offline RENAME TO okwhip_agent_owner_audit`)
	if f.counts(t) != before {
		t.Fatal("audit-failed issue left partial state")
	}
	_, reply, _ = f.request(t, "POST", "issue", "admin", bodyJSON(t, input), nil)
	var issued agent.IssuedToken
	decodeOwnerData(t, reply, &issued)
	before = f.counts(t)
	f.exec(t, `ALTER TABLE okwhip_agent_owner_audit RENAME TO owner_audit_offline`)
	_, reply, _ = f.request(t, "POST", "revoke", "admin", bodyJSON(t, agent.RevokeInput{ID: issued.ID, Confirm: true, IdempotencyKey: "fixture-owner-revoke-fault"}), nil)
	if reply.Success || reply.Code != 1005 {
		t.Fatal("audit-failed revoke reported success", reply.Code)
	}
	f.exec(t, `ALTER TABLE owner_audit_offline RENAME TO okwhip_agent_owner_audit`)
	if f.counts(t) != before {
		t.Fatal("audit-failed revoke left partial state")
	}
	if _, err := f.store.Authenticate(context.Background(), issued.Token); err != nil {
		t.Fatal("audit-failed revoke changed token authority")
	}
}
