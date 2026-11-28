package agenthttp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This uses real SDK clients and actual Go/PG services. It is an engineering
// test, not proof that either desktop application's MCP configuration is loaded.
func TestUMSDKActualGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("set UM_TEST_SDK=true after npm ci/build with Node 24")
	}
	f := newHTTPFixture(t)
	directory, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "mcp"))
	if err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("UM_NODE_BINARY")
	if node == "" {
		node = "node"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, filepath.Join(directory, "test", "actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_ACTUAL_TOKEN_HTTP=" + f.first.Token, "UM_ACTUAL_TOKEN_STDIO=" + f.second.Token}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic SDK engineering failed: %s", output)
	}
	var summary map[string]interface{}
	if json.Unmarshal(output, &summary) != nil || summary["desktop_clients_verified"] != false || summary["cross_read"] != true {
		t.Fatal("invalid engineering receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppression_audit`) != 2 {
		t.Fatal("SDK policy count/retry mismatch")
	}
	for _, client := range []string{"engineering-http", "engineering-stdio"} {
		row, err := f.db.GetOne(context.Background(), `SELECT COUNT(DISTINCT tool) AS tools FROM okwhip_agent_calls WHERE client_id=? AND status='success'`, client)
		if err != nil || row["tools"].Int() != 5 {
			t.Fatal("SDK five-tool audit incomplete")
		}
		if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions WHERE created_by=? AND source=?`, "agent:"+client, "agent:"+client) != 1 {
			t.Fatal("SDK identity provenance mismatch")
		}
	}
	rows, err := f.db.GetAll(context.Background(), `SELECT * FROM okwhip_agent_calls`)
	if err != nil {
		t.Fatal(err)
	}
	ledger, _ := json.Marshal(rows)
	for _, private := range []string{f.first.Token, f.second.Token, "@"} {
		if strings.Contains(string(ledger), private) {
			t.Fatal("call audit retained private input")
		}
	}
	t.Logf("%s", output)
	if directory := os.Getenv("UM_ARTIFACT_DIR"); directory != "" {
		if err = os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(directory, "sdk-real-go-pg.json"), output, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
