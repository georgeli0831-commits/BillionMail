package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var readOnlyBasics = []string{"suppression_check", "get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"}

const testGroup = 4242

// socketDir builds the production directory shape: root-owned, setgid 2750,
// non-root group. Ownership changes need root, as on the host.
func socketDir(t *testing.T) string {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("socket ownership tests need root, as the production core does")
	}
	dir := filepath.Join(t.TempDir(), "okwhip-mcp")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(dir, 0, testGroup); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, os.ModeSetgid|0o750); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestListenSocketShape(t *testing.T) {
	dir := socketDir(t)
	path := filepath.Join(dir, "agent.sock")
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	listener, err := listenSocket(path)
	if err != nil {
		t.Fatalf("valid directory refused: %v", err)
	}
	info, _ := os.Lstat(path)
	_, gid, _ := ownership(info)
	if info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0o660 || gid != testGroup {
		t.Fatalf("socket must be 0660 with the inherited group: %v gid=%d", info.Mode(), gid)
	}
	// The unprivileged SSH user (group member, not owner) can connect but can
	// neither remove the socket nor create an entry beside it.
	for parent := filepath.Dir(dir); parent != "/" && strings.HasPrefix(parent, os.TempDir()); parent = filepath.Dir(parent) {
		_ = os.Chmod(parent, 0o711)
	}
	probe := exec.Command("/usr/bin/python3", "-I", "-c", `import os, socket, sys
p = sys.argv[1]
s = socket.socket(socket.AF_UNIX); s.connect(p); s.close()
for attempt in (lambda: os.unlink(p), lambda: open(os.path.join(os.path.dirname(p), "planted"), "w")):
    try:
        attempt()
    except PermissionError:
        continue
    sys.exit("unprivileged user changed the socket directory")
print("ok")`, path)
	probe.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: testGroup}}
	if out, err := probe.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("group member access is not connect-only: %v %s", err, out)
	}
	_ = listener.Close()
	// A stale socket left by a crash is replaced.
	stale, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = stale.Close()
	if listener, err = listenSocket(path); err != nil {
		t.Fatalf("stale own socket not replaced: %v", err)
	}
	_ = listener.Close()

	refuse := func(name string, prepare func() string) {
		t.Helper()
		target := prepare()
		if l, err := listenSocket(target); err == nil {
			_ = l.Close()
			t.Fatalf("%s accepted", name)
		}
	}
	refuse("regular file at socket path", func() string {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	})
	_ = os.Remove(path)
	refuse("symlink at socket path", func() string {
		if err := os.Symlink("/etc/passwd", path); err != nil {
			t.Fatal(err)
		}
		return path
	})
	_ = os.Remove(path)
	for name, mode := range map[string]os.FileMode{"no setgid": 0o750, "world readable": os.ModeSetgid | 0o755, "group writable": os.ModeSetgid | 0o770, "group read missing": os.ModeSetgid | 0o710, "sticky": os.ModeSetgid | os.ModeSticky | 0o750} {
		refuse(name, func() string {
			if err := os.Chmod(dir, mode); err != nil {
				t.Fatal(err)
			}
			return path
		})
	}
	_ = os.Chmod(dir, os.ModeSetgid|0o750)
	refuse("root group", func() string {
		if err := os.Chown(dir, 0, 0); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, os.ModeSetgid|0o750)
		return path
	})
	_ = os.Chown(dir, 0, testGroup)
	_ = os.Chmod(dir, os.ModeSetgid|0o750)
	refuse("foreign owner", func() string {
		if err := os.Chown(dir, 1234, testGroup); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, os.ModeSetgid|0o750)
		return path
	})
	_ = os.Chown(dir, 0, testGroup)
	_ = os.Chmod(dir, os.ModeSetgid|0o750)
	refuse("symlinked directory", func() string {
		link := filepath.Join(filepath.Dir(dir), "linked")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(link, "agent.sock")
	})
	refuse("other socket name", func() string { return filepath.Join(dir, "other.sock") })
}

type socketClient struct{ path string }

func (c socketClient) do(t *testing.T, method, path, token string, headers map[string]string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", c.path)
	}}, Timeout: 5 * time.Second}
	var data string
	if body != nil {
		raw, _ := json.Marshal(body)
		data = string(raw)
	}
	req, err := http.NewRequest(method, "http://"+SocketHost+path, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var value map[string]interface{}
	_ = json.Unmarshal(raw, &value)
	return resp.StatusCode, value
}

func errorCode(value map[string]interface{}) string {
	e, _ := value["error"].(map[string]interface{})
	code, _ := e["code"].(string)
	return code
}

func issueRemote(f *httpFixture, client string, scopes []string, days int) (agent.IssuedToken, error) {
	return agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: scopes, ValidDays: days, Confirm: true, IdempotencyKey: fmt.Sprintf("remote-%s-%d-%d", client, days, len(scopes))})
}

func TestRemoteIssuanceProfile(t *testing.T) {
	f := newHTTPFixture(t)
	if _, err := issueRemote(f, "claude-remote", append([]string{"suppression_add"}, readOnlyBasics...), 7); err == nil {
		t.Fatal("write scope issued to a remote client")
	}
	for _, days := range []int{1, 6, 8, 30, 90} {
		if _, err := issueRemote(f, "codex-remote", readOnlyBasics, days); err == nil {
			t.Fatalf("remote token issued for %d days", days)
		}
	}
	issued, err := issueRemote(f, "claude-remote", readOnlyBasics, 0)
	if err != nil || issued.ExpiresAt-issued.CreatedAt != 604800 || issued.Token == "" {
		t.Fatalf("default remote issuance must be exactly seven days: %+v %v", issued.TokenMetadata, err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-desktop", Scopes: readOnlyBasics, Confirm: true, IdempotencyKey: "production-local-client"}); err == nil {
		t.Fatal("production issued a non-remote client")
	}
	want := []authz.Action{authz.SuppressionCheck, authz.TaskOverview, authz.APIOverviewStats, authz.TaskSendCountSummary}
	if got := agent.RemoteAvailableActions(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("production offered scopes are not the enabled read-only list: %v", got)
	}
}

func TestRemoteSocketGate(t *testing.T) {
	f := newHTTPFixture(t)
	dir := socketDir(t)
	old := socketPath
	socketPath = filepath.Join(dir, "agent.sock")
	t.Cleanup(func() { socketPath = old })
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	claude, err := issueRemote(f, "claude-remote", readOnlyBasics, 7)
	if err != nil {
		t.Fatal(err)
	}
	codex, err := issueRemote(f, "codex-remote", readOnlyBasics, 7)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := Start(context.Background(), f.db)
	if err != nil || runtime.server == nil {
		t.Fatalf("production socket listener did not start: %v", err)
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = runtime.Stop(stop)
	})
	c := socketClient{path: socketPath}
	as := func(client string) map[string]string { return map[string]string{RemoteHeader: client} }
	check := map[string]interface{}{"tool": "suppression_check", "arguments": map[string]interface{}{"recipient": "synthetic@example.org"}}
	add := map[string]interface{}{"tool": "suppression_add", "arguments": map[string]interface{}{"kind": "email", "value": "synthetic@example.org", "reason": "synthetic", "idempotency_key": "remote-write-1"}}

	for _, item := range []struct {
		client string
		token  agent.IssuedToken
	}{{"claude-remote", claude}, {"codex-remote", codex}} {
		status, value := c.do(t, "GET", CatalogPath, item.token.Token, as(item.client), nil)
		tools, _ := value["tools"].([]interface{})
		if status != 200 || len(tools) != len(readOnlyBasics) {
			t.Fatalf("%s catalog: %d %v", item.client, status, value)
		}
		for _, raw := range tools {
			tool := raw.(map[string]interface{})
			if !agent.IsRemoteReadOnlyAction(authz.Action(tool["name"].(string))) || tool["annotations"].(map[string]interface{})["readOnlyHint"] != true {
				t.Fatalf("non read-only tool advertised: %v", tool["name"])
			}
		}
		if status, value = c.do(t, "POST", CallPath, item.token.Token, as(item.client), check); status != 200 {
			t.Fatalf("%s read refused: %d %v", item.client, status, value)
		}
		if status, value = c.do(t, "POST", CallPath, item.token.Token, as(item.client), add); status != 403 || errorCode(value) != "FORBIDDEN" {
			t.Fatalf("%s write not refused: %d %v", item.client, status, value)
		}
	}
	if n := f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`); n != 0 {
		t.Fatalf("remote write changed suppressions: %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='suppression_add'`); n != 2 {
		t.Fatalf("refused remote writes must be audited: %d", n)
	}

	refusals := []struct {
		name    string
		token   string
		headers map[string]string
		status  int
	}{
		{"no client header", claude.Token, nil, 403},
		{"crossed client", claude.Token, as("codex-remote"), 401},
		{"crossed client reverse", codex.Token, as("claude-remote"), 401},
		{"local client name", claude.Token, as("codex-desktop"), 403},
		{"local full token", f.first.Token, as("claude-remote"), 401},
		{"wrong host", claude.Token, map[string]string{RemoteHeader: "claude-remote", "Host": "127.0.0.1:18951"}, 403},
		{"browser origin", claude.Token, map[string]string{RemoteHeader: "claude-remote", "Origin": "http://okwhip-mcp"}, 403},
		{"no bearer", "", as("claude-remote"), 401},
	}
	for _, r := range refusals {
		if status, value := c.do(t, "GET", CatalogPath, r.token, r.headers, nil); status != r.status {
			t.Fatalf("%s: got %d want %d %v", r.name, status, r.status, value)
		}
	}
	if status, _ := c.do(t, "GET", "/api/languages/get", claude.Token, as("claude-remote"), nil); status != 404 {
		t.Fatal("other path served on the remote socket")
	}

	// Stored rows outside the remote profile are refused even if valid locally.
	f.exec(t, `UPDATE okwhip_agent_tokens SET expires_at=created_at+8*86400 WHERE id=?`, codex.ID)
	if status, _ := c.do(t, "GET", CatalogPath, codex.Token, as("codex-remote"), nil); status != 401 {
		t.Fatal("lifetime above seven days accepted")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET expires_at=created_at+7*86400, scopes=CAST(? AS JSONB) WHERE id=?`, `["get_task_overview","suppression_add"]`, codex.ID)
	if status, _ := c.do(t, "GET", CatalogPath, codex.Token, as("codex-remote"), nil); status != 401 {
		t.Fatal("stored write scope accepted")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes=CAST(? AS JSONB), expires_at=? WHERE id=?`, `["get_task_overview"]`, time.Now().Unix()-1, codex.ID)
	if status, _ := c.do(t, "GET", CatalogPath, codex.Token, as("codex-remote"), nil); status != 401 {
		t.Fatal("expired remote token accepted")
	}

	// Revoking one client leaves the other usable until its own revocation.
	f.exec(t, `UPDATE okwhip_agent_tokens SET expires_at=created_at+7*86400 WHERE id=?`, codex.ID)
	if _, err := agent.NewStore(f.db).Revoke(context.Background(), f.owner, agent.RevokeInput{ID: claude.ID, Confirm: true, IdempotencyKey: "remote-revoke-claude"}); err != nil {
		t.Fatal(err)
	}
	if status, value := c.do(t, "GET", CatalogPath, claude.Token, as("claude-remote"), nil); status != 401 || errorCode(value) != "UNAUTHORIZED" {
		t.Fatalf("revoked token accepted: %d", status)
	}
	if status, _ := c.do(t, "GET", CatalogPath, codex.Token, as("codex-remote"), nil); status != 200 {
		t.Fatal("revoking one client affected the other")
	}
}

func TestProductionListenerModes(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv(agent.RemoteModeEnv, "")
	if _, err := Start(context.Background(), nil); err == nil {
		t.Fatal("production MCP without remote mode accepted")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "")
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	if _, err := Start(context.Background(), nil); err == nil {
		t.Fatal("remote mode outside production accepted")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	old := socketPath
	socketPath = filepath.Join(t.TempDir(), "missing", "agent.sock")
	t.Cleanup(func() { socketPath = old })
	if _, err := Start(context.Background(), nil); err == nil {
		t.Fatal("missing socket directory accepted")
	}
}

// TestRelayEndToEnd runs the reviewed Python relay (contract v1) against the
// real production socket gate, the way the SSH forced command would.
func TestRelayEndToEnd(t *testing.T) {
	f := newHTTPFixture(t)
	dir := socketDir(t)
	old := socketPath
	socketPath = filepath.Join(dir, "agent.sock")
	t.Cleanup(func() { socketPath = old })
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	claude, err := issueRemote(f, "claude-remote", readOnlyBasics, 7)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := Start(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = runtime.Stop(stop)
	})
	relayPath, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "deploy", "production", "mcp", "okwhip-mcp-relay"))
	if err != nil {
		t.Fatal(err)
	}
	harness := `import importlib.machinery as m, importlib.util as u, os, sys
l = m.SourceFileLoader("relay", sys.argv[1]); s = u.spec_from_loader("relay", l); r = u.module_from_spec(s); l.exec_module(r)
sys.exit(r.main(["relay", sys.argv[2]], dict(os.environ), sys.stdin.buffer, sys.stdout.buffer, sys.stderr.buffer, sys.argv[3]))`
	run := func(client string, envelope interface{}) (int, map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(envelope)
		cmd := exec.Command("/usr/bin/python3", "-I", "-c", harness, relayPath, client, socketPath)
		cmd.Env = []string{"SSH_ORIGINAL_COMMAND=okwhip-mcp-v1"}
		cmd.Stdin = strings.NewReader(string(raw))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("relay failed: %v", err)
		}
		var reply map[string]interface{}
		if json.Unmarshal(out, &reply) != nil || reply["version"] != float64(1) {
			t.Fatalf("relay output is not the v1 envelope: %s", out)
		}
		body, _ := reply["body"].(map[string]interface{})
		return int(reply["status"].(float64)), body
	}
	bearer := "Bearer " + claude.Token
	status, body := run("claude-remote", map[string]interface{}{"version": 1, "operation": "catalog", "authorization": bearer})
	if tools, _ := body["tools"].([]interface{}); status != 200 || len(tools) != len(readOnlyBasics) {
		t.Fatalf("relay catalog: %d %v", status, body)
	}
	status, _ = run("claude-remote", map[string]interface{}{"version": 1, "operation": "call", "authorization": bearer, "tool": "suppression_check", "arguments": map[string]interface{}{"recipient": "synthetic@example.org"}})
	if status != 200 {
		t.Fatalf("relay read: %d", status)
	}
	status, body = run("claude-remote", map[string]interface{}{"version": 1, "operation": "call", "authorization": bearer, "tool": "suppression_add", "arguments": map[string]interface{}{"kind": "email", "value": "synthetic@example.org", "reason": "synthetic", "idempotency_key": "relay-write-1"}})
	if status != 403 || errorCode(body) != "FORBIDDEN" {
		t.Fatalf("relay write not refused: %d %v", status, body)
	}
	// The authorized key decides the client; the claude token under the codex key is refused.
	if status, body = run("codex-remote", map[string]interface{}{"version": 1, "operation": "catalog", "authorization": bearer}); status != 401 {
		t.Fatalf("crossed key/token accepted: %d %v", status, body)
	}
}
