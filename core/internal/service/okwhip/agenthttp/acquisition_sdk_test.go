package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestW2ActualSDKGoPostgres(t *testing.T) {
	if os.Getenv("UM_TEST_SDK") != "true" {
		t.Skip("Node24 and shared PG lease required")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
	f, companyID := whatsappFixture(t)
	ctx := context.Background()
	for _, statement := range whatsappacquire.SchemaStatements() {
		f.exec(t, statement)
	}
	a := sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "w2-sdk-evidence"}
	detail, err := sourcing.NewStore(f.db).AddEvidence(ctx, companyID, 1, sourcing.EvidenceInput{Field: "whatsapp_url", Value: "https://wa.me/12025550100", Kind: "web_page", SourceURL: "https://synthetic.example.invalid/contact", RetrievedAt: time.Now().Unix(), Excerpt: "https://wa.me/12025550100", Label: "fact", BasisEvidenceIDs: []int64{}}, a)
	if err != nil {
		t.Fatal(err)
	}
	input := whatsappacquire.StartInput{StrategyID: detail.Company.StrategyID, StrategyVersion: 1, Filters: sourcingConfig().Filters, ChannelFilters: whatsappacquire.ChannelFilters{Availability: "whatsapp_link", Provenance: "sourced", Identity: "unlinked", Followup: "none"}}
	raw, _ := json.Marshal(input)
	scopes := []string{}
	for _, action := range authz.WhatsAppAcquisitionAgentActions() {
		scopes = append(scopes, string(action))
	}
	issued := []agent.IssuedToken{}
	for _, label := range []string{"http", "stdio"} {
		token, err := agent.NewStore(f.db).Issue(ctx, f.owner, agent.IssueInput{ClientID: "sdk-w2-" + label, Scopes: scopes, Confirm: true, IdempotencyKey: "sdk-w2-issue-" + label})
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
	command := exec.CommandContext(child, node, filepath.Join(directory, "test", "acquisition-actual-core.mjs"))
	command.Dir = directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "UM_ACTUAL_CORE_ORIGIN=" + f.server.URL, "UM_ACTUAL_TOKEN_HTTP=" + issued[0].Token, "UM_ACTUAL_TOKEN_STDIO=" + issued[1].Token, "W2_ACTUAL_START_INPUT=" + string(raw)}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("W2 SDK engineering failed: %s", output)
	}
	var receipt map[string]any
	if json.Unmarshal(output, &receipt) != nil || receipt["successful_tools_per_client"] != float64(3) || receipt["desktop_clients_verified"] != false {
		t.Fatal("invalid receipt")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_acquire_runs`) != 2 {
		t.Fatal("query scope created customer/channel identity")
	}
	t.Log(fmt.Sprint(string(output)))
	if artifact := os.Getenv("W2_ARTIFACT_DIR"); artifact != "" {
		if os.MkdirAll(artifact, 0700) != nil || os.WriteFile(filepath.Join(artifact, "acquisition-sdk-real-go-pg.json"), output, 0600) != nil {
			t.Fatal("receipt not saved")
		}
	}
}
