package agenthttp

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUMExactArgumentsAndOrigin(t *testing.T) {
	for _, raw := range []string{`{"Recipient":"one@example.invalid"}`, `{"recipient":"one@example.invalid","recipient":"two@example.invalid"}`, `{"recipient":null}`, `[]`, `null`, `{} {}`} {
		var args checkArgs
		if strict(json.RawMessage(raw), &args) == nil {
			t.Fatal("non-exact JSON accepted")
		}
	}
	var times timeArgs
	if strict(json.RawMessage(`{"start_time":null}`), &times) == nil {
		t.Fatal("explicit null accepted for integer")
	}
	var args checkArgs
	if strict(json.RawMessage(`{"recipient":"one@example.invalid"}`), &args) != nil || args.Recipient != "one@example.invalid" {
		t.Fatal("valid exact JSON refused")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED"} {
		t.Setenv(flag, "true")
	}
	for _, origins := range [][]string{{""}, {"http://127.0.0.1:18951", "https://outside.invalid"}} {
		request := httptest.NewRequest("GET", "http://127.0.0.1:18951"+CatalogPath, nil)
		request.RemoteAddr = "127.0.0.1:1"
		request.Header["Origin"] = origins
		request.Header.Set("Authorization", "Bearer bmcp_"+strings.Repeat("a", 43))
		response := httptest.NewRecorder()
		Handler(nil, "127.0.0.1:18951").ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatal("ambiguous Origin reached authentication")
		}
	}
}

func TestUMRuntimeParentCancelsBlockedQuery(t *testing.T) {
	f := newHTTPFixture(t)
	lock, err := f.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.Exec(`LOCK TABLE mailstat_send_mails IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runtime := serve(ctx, listener, Handler(f.db, listener.Addr().String()))
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = runtime.Stop(stop)
	}()
	finished := make(chan int, 1)
	go func() {
		request, _ := http.NewRequest("POST", "http://"+listener.Addr().String()+CallPath, strings.NewReader(`{"tool":"get_task_overview","arguments":{"start_time":100,"end_time":200}}`))
		request.Header.Set("Authorization", "Bearer "+f.first.Token)
		request.Header.Set("Content-Type", "application/json")
		response, err := (&http.Client{Timeout: 3 * time.Second}).Do(request)
		if err != nil {
			finished <- 0
			return
		}
		defer response.Body.Close()
		finished <- response.StatusCode
	}()
	blocked := false
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		count := f.count(t, `SELECT COUNT(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND datname=current_database() AND wait_event_type='Lock' AND query LIKE '%mailstat_send_mails%'`)
		if count > 0 {
			blocked = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("actual blocked query was not reached")
	}
	cancel()
	select {
	case status := <-finished:
		if status == 200 {
			t.Fatal("cancelled runtime completed business successfully")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("parent cancellation did not cancel blocked business query")
	}
	_ = lock.Rollback()
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='success'`) != 0 {
		t.Fatal("cancelled call recorded as success")
	}
}
