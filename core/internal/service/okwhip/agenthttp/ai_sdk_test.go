package agenthttp

import (
	"billionmail-core/internal/service/okwhip/sourcingai"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIActualSDKGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("Node24 and shared PG lease opt-in required")
	}
	directory, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "mcp"))
	if err != nil {
		t.Fatal(err)
	}
	f := aiHTTPFixture(t, true)
	args := seedAIHTTP(t, f)
	t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "true")
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("UM_NODE_BINARY")
	if node == "" {
		node = "/opt/homebrew/opt/node@24/bin/node"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, filepath.Join(directory, "test", "ai-actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_ACTUAL_TOKEN_HTTP=" + f.first.Token, "UM_ACTUAL_TOKEN_STDIO=" + f.second.Token, "U5_ACTUAL_ARGS=" + strings.ReplaceAll(string(raw), ":null", ":[]")}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic AI SDK engineering failed: %s", output)
	}
	var summary map[string]any
	if json.Unmarshal(output, &summary) != nil || summary["desktop_clients_verified"] != false || summary["other_client_rejected"] != true || summary["successful_ai_tools_per_client"] != float64(5) {
		t.Fatal("invalid AI SDK engineering receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs WHERE status='cancelled'`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_audit`) != 4 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_results`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("SDK AI mutation/audit/no-send invariant failed")
	}
	rows, err := f.db.GetAll(ctx, `SELECT id FROM okwhip_sourcing_ai_runs`)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if _, err := sourcingai.NewStore(f.db).Get(ctx, row["id"].String(), f.owner); err != nil {
			t.Fatal("owner could not read SDK-created task", err)
		}
	}
	t.Logf("%s", output)
	if artifact := os.Getenv("U5_ARTIFACT_DIR"); artifact != "" {
		if os.MkdirAll(artifact, 0700) != nil || os.WriteFile(filepath.Join(artifact, "ai-sdk-real-go-pg.json"), output, 0600) != nil {
			t.Fatal("AI engineering artifact unavailable")
		}
	}
}
