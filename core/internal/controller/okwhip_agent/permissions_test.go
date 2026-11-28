package okwhip_agent_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestUMOwnerHTTPJWTAuthorityAndNoMCPExemption(t *testing.T) {
	f := newOwnerFixture(t, true)
	before := f.counts(t)
	for _, endpoint := range []struct{ method, action, body string }{{"GET", "clients", ""}, {"POST", "issue", bodyJSON(t, issueInput("rejected-owner", "fixture-denied-owner"))}, {"POST", "revoke", bodyJSON(t, map[string]interface{}{"id": f.bootstrap.ID, "confirm": true, "idempotency_key": "fixture-denied-revoke"})}} {
		for _, role := range []string{"", "readonly", "inactive", "agent", "raw-mcp"} {
			want := http.StatusUnauthorized
			if role == "readonly" || role == "agent" {
				want = http.StatusForbidden
			}
			status, reply, _ := f.request(t, endpoint.method, endpoint.action, role, endpoint.body, nil)
			if status != want || reply.Success {
				t.Fatalf("%s role=%q got status=%d code=%d want=%d", endpoint.action, role, status, reply.Code, want)
			}
		}
	}
	if f.counts(t) != before {
		t.Fatal("refused owner operations changed account/token/audit state")
	}
	if _, err := f.store.Authenticate(context.Background(), f.bootstrap.Token); err != nil {
		t.Fatal("refused revoke changed existing token")
	}
	status, reply, headers := f.request(t, "GET", "clients", "admin", "", nil)
	if status != 200 || !reply.Success {
		t.Fatal("real admin JWT refused", status, reply.Code)
	}
	if cookie := headers.Get("Set-Cookie"); cookie != "" {
		cookie = strings.Split(cookie, ";")[0]
		status, reply, _ = f.request(t, "GET", "clients", "", "", map[string]string{"Cookie": cookie})
		if status != 401 || reply.Success {
			t.Fatal("session cookie replaced required JWT", status, reply.Code)
		}
		status, reply, _ = f.request(t, "GET", "clients", "admin", "", map[string]string{"Cookie": cookie})
		if status != 200 || !reply.Success {
			t.Fatal("admin JWT with memory session refused", status, reply.Code)
		}
	}
}

func TestUMOwnerHTTPDisabledAndMismatchedFlagsNeverUseLegacyBypass(t *testing.T) {
	f := newOwnerFixture(t, true)
	before := f.counts(t)
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "false")
		for _, endpoint := range []struct{ method, action, body string }{{"GET", "clients", ""}, {"POST", "issue", bodyJSON(t, issueInput("disabled-owner", "fixture-disabled-issue"))}, {"POST", "revoke", bodyJSON(t, map[string]interface{}{"id": f.bootstrap.ID, "confirm": true, "idempotency_key": "fixture-disabled-revoke"})}} {
			status, reply, _ := f.request(t, endpoint.method, endpoint.action, "admin", endpoint.body, nil)
			if status != 404 || reply.Success {
				t.Fatalf("%s flag=%s bypassed: status=%d code=%d", endpoint.action, flag, status, reply.Code)
			}
		}
		t.Setenv(flag, "true")
	}
	if f.counts(t) != before {
		t.Fatal("disabled endpoints changed account/token/audit state")
	}
	status, reply, _ := f.request(t, "GET", "clients", "admin", "", nil)
	if status != 200 || !reply.Success {
		t.Fatal("restored flags did not recover", status, reply.Code)
	}
}

func TestUMOwnerHTTPDefaultOffHasNoManagementBindings(t *testing.T) {
	f := newOwnerFixture(t, false)
	before := f.counts(t)
	for _, endpoint := range []struct{ method, action string }{{"GET", "clients"}, {"POST", "issue"}, {"POST", "revoke"}} {
		status, reply, _ := f.request(t, endpoint.method, endpoint.action, "admin", `{}`, nil)
		if status != 404 || reply.Success {
			t.Fatal("default-off management route remained", endpoint.action, status, reply.Code)
		}
	}
	if f.counts(t) != before {
		t.Fatal("default-off request changed storage")
	}
}
