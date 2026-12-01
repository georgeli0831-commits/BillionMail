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

func TestDraftSDKActualGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("opt-in SDK engineering test with Node24")
	}
	f := draftFixture(t)
	first := draftToken(t, f, "codex-drafts")
	second := draftToken(t, f, "claude-drafts")
	directory, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "mcp"))
	if err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("UM_NODE_BINARY")
	if node == "" {
		node = "node"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, filepath.Join(directory, "test", "drafts-actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_DRAFT_TOKEN=" + first.Token, "UM_OTHER_DRAFT_TOKEN=" + second.Token, "UM_OLD_TOKEN=" + f.first.Token}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic SDK acceptance failed: %s", output)
	}
	var receipt map[string]any
	if json.Unmarshal(output, &receipt) != nil || receipt["actual_go_postgres"] != true || receipt["desktop_clients_verified"] != false {
		t.Fatal("invalid engineering receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM email_templates`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_mcp_drafts WHERE version=2`) != 1 {
		t.Fatal("SDK repeated or lost writes")
	}
	t.Logf("%s", output)
}
