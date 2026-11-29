package okwhip_agent_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestUMOwnerHTTPStrictIssueJSONAndConfirmation(t *testing.T) {
	f := newOwnerFixture(t, true)
	before := f.counts(t)
	cases := []struct {
		name   string
		change func(string) string
	}{
		{"unconfirmed", func(raw string) string { return strings.Replace(raw, `"confirm":true`, `"confirm":false`, 1) }},
		{"unknown_source", func(raw string) string { return strings.TrimSuffix(raw, "}") + `,"source":"public"}` }},
		{"unknown_actor", func(raw string) string { return strings.TrimSuffix(raw, "}") + `,"actor":"admin"}` }},
		{"oversize_valid_json", func(raw string) string { return raw + strings.Repeat(" ", 4097) }},
		{"trailing_document", func(raw string) string { return raw + ` {}` }},
		{"uppercase_key", func(raw string) string { return strings.Replace(raw, `"client_id":`, `"CLIENT_ID":`, 1) }},
		{"duplicate_confirm", func(raw string) string {
			return strings.Replace(raw, `"confirm":true`, `"confirm":false,"confirm":true`, 1)
		}},
		{"null_scalar", func(raw string) string { return strings.Replace(raw, `"valid_days":0`, `"valid_days":null`, 1) }},
	}
	for index, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input := issueInput(fmt.Sprintf("rejected-%d", index), fmt.Sprintf("fixture-rejected-%d", index))
			status, reply, _ := f.request(t, "POST", "issue", "admin", test.change(bodyJSON(t, input)), nil)
			if status != 200 || reply.Success || reply.Code != 1003 {
				t.Fatalf("invalid owner JSON accepted: status=%d code=%d success=%t", status, reply.Code, reply.Success)
			}
		})
	}
	if f.counts(t) != before {
		t.Fatal("invalid owner body wrote account/token/audit")
	}
}

func TestUMOwnerHTTPStrictRevokeJSONAndConfirmation(t *testing.T) {
	f := newOwnerFixture(t, true)
	before := f.counts(t)
	base := bodyJSON(t, map[string]interface{}{"id": f.bootstrap.ID, "confirm": true, "idempotency_key": "fixture-revoke-boundary"})
	for index, body := range []string{
		strings.Replace(base, `"confirm":true`, `"confirm":false`, 1),
		strings.TrimSuffix(base, "}") + `,"source":"system"}`,
		strings.Replace(base, `"id":`, `"ID":`, 1),
		strings.Replace(base, `"confirm":true`, `"confirm":false,"confirm":true`, 1),
		base + strings.Repeat(" ", 4097),
	} {
		status, reply, _ := f.request(t, "POST", "revoke", "admin", body, nil)
		if status != 200 || reply.Success || reply.Code != 1003 {
			t.Fatalf("invalid revoke body %d accepted: status=%d code=%d success=%t", index, status, reply.Code, reply.Success)
		}
	}
	if f.counts(t) != before {
		t.Fatal("invalid revoke wrote owner audit")
	}
	if _, err := f.store.Authenticate(context.Background(), f.bootstrap.Token); err != nil {
		t.Fatal("invalid revoke disabled token")
	}
}
