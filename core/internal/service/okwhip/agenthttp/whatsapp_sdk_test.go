package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestW1ActualSDKGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("Node24 and shared PG lease opt-in required")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	f, companyID := whatsappFixture(t)
	scopes := []string{}
	for _, action := range authz.WhatsAppAgentActions() {
		scopes = append(scopes, string(action))
	}
	ctx := context.Background()
	issued := []agent.IssuedToken{}
	for _, label := range []string{"http", "stdio"} {
		token, err := agent.NewStore(f.db).Issue(ctx, f.owner, agent.IssueInput{ClientID: "sdk-w1-" + label, Scopes: scopes, Confirm: true, IdempotencyKey: "sdk-w1-issue-" + label})
		if err != nil {
			t.Fatal(err)
		}
		issued = append(issued, token)
	}
	directory, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "mcp"))
	if err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("UM_NODE_BINARY")
	if node == "" {
		node = "/opt/homebrew/opt/node@24/bin/node"
	}
	child, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	command := exec.CommandContext(child, node, filepath.Join(directory, "test", "whatsapp-actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_ACTUAL_TOKEN_HTTP=" + issued[0].Token, "UM_ACTUAL_TOKEN_STDIO=" + issued[1].Token, fmt.Sprintf("W1_ACTUAL_COMPANY_ID=%d", companyID)}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic W1 SDK engineering failed: %s", output)
	}
	var receipt map[string]any
	if json.Unmarshal(output, &receipt) != nil || receipt["desktop_clients_verified"] != false || receipt["successful_tools_per_client"] != float64(13) || receipt["provider_connected"] != false {
		t.Fatal("invalid W1 engineering receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_audit`) != 14 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_drafts`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_tasks WHERE status='done'`) != 2 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_events WHERE source<>'manual'`) != 0 {
		t.Fatal("SDK W1 mutation/audit/no-provider invariant failed")
	}
	t.Logf("%s", output)
	if artifact := os.Getenv("W1_ARTIFACT_DIR"); artifact != "" {
		if os.MkdirAll(artifact, 0700) != nil || os.WriteFile(filepath.Join(artifact, "whatsapp-sdk-real-go-pg.json"), output, 0600) != nil {
			t.Fatal("W1 engineering artifact unavailable")
		}
	}
}
