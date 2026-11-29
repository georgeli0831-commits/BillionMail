package agenthttp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestU3SearchSDKActualGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("set UM_TEST_SDK=true with Node24 and shared PG lease")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY", "")
	f := searchFixture(t, true)
	strategy := seedSearch(t, f)
	raw, err := json.Marshal(strategy)
	if err != nil {
		t.Fatal(err)
	}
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
	command := exec.CommandContext(ctx, node, filepath.Join(directory, "test", "search-actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_ACTUAL_TOKEN_HTTP=" + f.first.Token, "UM_ACTUAL_TOKEN_STDIO=" + f.second.Token, "U3_ACTUAL_STRATEGY=" + string(raw)}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic search SDK engineering failed: %s", output)
	}
	var summary map[string]any
	if json.Unmarshal(output, &summary) != nil || summary["desktop_clients_verified"] != false || summary["cross_read"] != true {
		t.Fatal("invalid search engineering receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_runs`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_audit`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_discovery_runs`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("SDK search mutation, audit or provider-gate invariant failed")
	}
	t.Logf("%s", output)
	if directory := os.Getenv("U3_SEARCH_ARTIFACT_DIR"); directory != "" {
		if err = os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(directory, "search-sdk-real-go-pg.json"), output, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
