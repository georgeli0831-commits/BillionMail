package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func call(tool string, args interface{}) map[string]interface{} {
	return map[string]interface{}{"tool": tool, "arguments": args}
}

func TestUMAgentHTTPBusinessAndCrossRead(t *testing.T) {
	f := newHTTPFixture(t)
	status, body := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(body["tools"].([]interface{})) != 5 {
		t.Fatal("exact five-tool catalog unavailable")
	}
	input := map[string]interface{}{"kind": "email", "value": "cross@example.invalid", "reason": "synthetic opt-out", "idempotency_key": "synthetic-shared-write"}
	status, body = f.request(t, "POST", CallPath, f.first.Token, call("suppression_add", input), nil)
	if status != 200 {
		t.Fatal("add failed")
	}
	entry := body["result"].(map[string]interface{})
	if entry["created_by"] != "agent:engineering-http" || entry["source"] != "agent:engineering-http" {
		t.Fatal("untrusted provenance")
	}
	status, replay := f.request(t, "POST", CallPath, f.first.Token, call("suppression_add", input), nil)
	if status != 200 || replay["result"].(map[string]interface{})["id"] != entry["id"] {
		t.Fatal("idempotent retry changed result")
	}
	status, body = f.request(t, "POST", CallPath, f.second.Token, call("suppression_check", map[string]interface{}{"recipient": "cross@example.invalid"}), nil)
	if status != 200 || body["result"].(map[string]interface{})["suppressed"] != true {
		t.Fatal("cross-client readback failed")
	}
	for _, tool := range []string{"get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"} {
		args := map[string]interface{}{"start_time": 100, "end_time": 200}
		if strings.Contains(tool, "count") {
			args["task_id"] = 7
		}
		status, body = f.request(t, "POST", CallPath, f.second.Token, call(tool, args), nil)
		if status != 200 {
			t.Fatalf("aggregate %s failed", tool)
		}
		if _, exists := body["result"].(map[string]interface{})["minute_details"]; exists {
			t.Fatal("summary exposed minute rows")
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='success'`) != 6 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppression_audit`) != 1 {
		t.Fatal("completion audit or replay audit mismatch")
	}
	if _, err := agent.NewStore(f.db).Revoke(context.Background(), f.owner, agent.RevokeInput{ID: f.first.ID, Confirm: true, IdempotencyKey: "synthetic-revoke-http"}); err != nil {
		t.Fatal(err)
	}
	status, _ = f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 401 {
		t.Fatal("revocation not immediate")
	}
}

func TestUMAgentHTTPBoundariesAndFailures(t *testing.T) {
	f := newHTTPFixture(t)
	for _, test := range []struct {
		method, path, token string
		body                interface{}
		headers             map[string]string
		status              int
	}{
		{"GET", CatalogPath, "", nil, map[string]string{"Cookie": "session=synthetic; token=" + f.first.Token}, 401},
		{"GET", CatalogPath, "synthetic-console-jwt", nil, nil, 401},
		{"GET", CatalogPath, f.first.Token, nil, map[string]string{"Host": "outside.invalid"}, 403},
		{"GET", CatalogPath, f.first.Token, nil, map[string]string{"Origin": "https://outside.invalid"}, 403},
		{"POST", CatalogPath, f.first.Token, map[string]interface{}{}, nil, 404},
		{"GET", CatalogPath + "/extra", f.first.Token, nil, nil, 404},
		{"GET", CatalogPath + "?token=not-used", f.first.Token, nil, nil, 400},
		{"POST", CallPath, f.first.Token, call("suppression_remove", map[string]interface{}{"id": 1}), nil, 403},
		{"POST", CallPath, f.first.Token, call("suppression_add", map[string]interface{}{"kind": "email", "value": "bad@example.invalid", "reason": "synthetic", "source": "public", "idempotency_key": "synthetic-forged-source"}), nil, 400},
		{"POST", CallPath, f.first.Token, call("get_task_overview", map[string]interface{}{"start_time": 1, "end_time": 4102444800}), nil, 400},
		{"POST", CallPath, f.first.Token, call("suppression_check", map[string]interface{}{"recipient": strings.Repeat("x", 9000)}), nil, 400},
	} {
		status, body := f.request(t, test.method, test.path, test.token, test.body, test.headers)
		if status != test.status || body["result"] != nil {
			t.Fatalf("boundary %s %s: status=%d expected=%d", test.method, test.path, status, test.status)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal("refused requests wrote policy")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='unknown' AND status='denied'`) != 1 {
		t.Fatal("unknown tool not safely audited")
	}
	f.exec(t, `ALTER TABLE mailstat_opened RENAME TO held_opened`)
	status, body := f.request(t, "POST", CallPath, f.first.Token, call("get_task_overview", map[string]interface{}{"start_time": 100, "end_time": 200}), nil)
	if status != 503 || body["result"] != nil {
		t.Fatal("database fault fabricated zero statistics")
	}
	f.exec(t, `ALTER TABLE held_opened RENAME TO mailstat_opened`)
}

func TestUMAgentHTTPDefaultOffAndPeer(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "false")
	runtime, err := Start(context.Background(), nil)
	if err != nil || runtime.Stop(context.Background()) != nil {
		t.Fatal("off mode started a dependency")
	}
	w := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "http://127.0.0.1:18951"+CatalogPath, nil)
	request.RemoteAddr = "127.0.0.1:1"
	Handler(nil, "127.0.0.1:18951").ServeHTTP(w, request)
	if w.Code != http.StatusNotFound {
		t.Fatal("off handler exposed catalog")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	w = httptest.NewRecorder()
	request.RemoteAddr = "198.51.100.1:1"
	Handler(nil, "127.0.0.1:18951").ServeHTTP(w, request)
	if w.Code != http.StatusForbidden {
		t.Fatal("non-loopback peer accepted")
	}
	for _, value := range []string{"0", "65536", "-1", "localhost:18951", "80"} {
		t.Setenv("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT", value)
		if _, err := AddressFromEnv(); err == nil {
			t.Fatal("invalid port accepted")
		}
	}
}
