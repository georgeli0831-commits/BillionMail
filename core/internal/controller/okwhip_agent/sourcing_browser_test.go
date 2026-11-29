package okwhip_agent_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Manual, local-only fixture. It deliberately does not connect any actual MCP
// desktop client. The existing engineering bootstrap belongs only to this
// isolated schema and disappears on cleanup; no desktop credential is issued.
func TestU3BrowserPreview(t *testing.T) {
	if os.Getenv("U3_BROWSER_PREVIEW") != "true" {
		t.Skip("manual original-UI Go/PG fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	if os.Getenv("W2_BROWSER_PREVIEW") == "true" {
		t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
		t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
		t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
		t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "false")
	}
	if os.Getenv("U5_BROWSER_PREVIEW") == "true" {
		t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
		t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "false")
	}
	if os.Getenv("W1_BROWSER_PREVIEW") == "true" {
		t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	}
	f := newSourcingOwnerFixture(t)
	if os.Getenv("U5_BROWSER_PREVIEW") == "true" {
		startBrowserAI(t, f)
	}
	if os.Getenv("W1_BROWSER_PREVIEW") == "true" {
		seedBrowserWhatsAppCompany(t, f)
	}
	if os.Getenv("W2_BROWSER_PREVIEW") == "true" {
		seedBrowserAcquisition(t, f)
	}
	f.exec(t, `INSERT INTO bm_contact_groups VALUES(201,'合成食品服务客户组')`)
	directory := os.Getenv("U3_PREVIEW_ARTIFACT_DIR")
	if !filepath.IsAbs(directory) {
		t.Fatal("absolute private fixture directory required")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal("private fixture directory unavailable")
	}
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal("private fixture directory mode unavailable")
	}
	manifest := filepath.Join(directory, "private-manifest.json")
	secret, _ := json.Marshal(map[string]string{"owner_origin": f.origin, "admin_jwt": f.jwt["admin"]})
	if err := os.WriteFile(manifest, secret, 0600); err != nil {
		t.Fatal("private fixture manifest unavailable")
	}
	t.Cleanup(func() { _ = os.Remove(manifest) })
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal("fixture project root unavailable")
	}
	child := exec.CommandContext(ctx, "/usr/bin/python3", filepath.Join(root, "mcp", "dev", "u3-preview.py"))
	child.Env = append(os.Environ(), "UM_ACCEPTANCE_MANIFEST="+manifest)
	if child.Start() != nil {
		t.Fatal("fixture browser bridge failed")
	}
	t.Cleanup(func() { cancel(); _ = child.Wait() })
	ready := false
	for attempt := 0; attempt < 30; attempt++ {
		response, err := (&http.Client{Timeout: time.Second}).Get("http://127.0.0.1:4360/api/settings/get_version")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatal("fixture UI not ready")
	}
	status := filepath.Join(directory, "public-status.json")
	writeStatus := func(ready bool) {
		counts := map[string]any{"ready": ready, "synthetic": true, "desktop_clients_verified": false, "mail_engine_running": false, "companies": f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`), "strategies": f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_strategies`), "original_contacts": f.count(t, `SELECT COUNT(*) FROM bm_contacts`), "prospects": f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_prospects`)}
		if os.Getenv("U5_BROWSER_PREVIEW") == "true" {
			counts["ai_rules_runs"] = f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`)
			counts["ai_results"] = f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_results`)
			counts["ai_research_enabled"] = false
		}
		if os.Getenv("W1_BROWSER_PREVIEW") == "true" {
			counts["whatsapp_identities"] = f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`)
			counts["whatsapp_drafts"] = f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_drafts`)
			counts["whatsapp_events"] = f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_events`)
			counts["whatsapp_provider_connected"] = false
		}
		if os.Getenv("W2_BROWSER_PREVIEW") == "true" {
			counts["whatsapp_acquisition_runs"] = f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_acquire_runs`)
			counts["whatsapp_acquisition_transfers"] = f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_acquisition_transfers`)
		}
		raw, _ := json.MarshalIndent(counts, "", "  ")
		_ = os.WriteFile(status, raw, 0600)
	}
	writeStatus(true)
	t.Log("U3_BROWSER_READY: original Vue + real Go/JWT + isolated PG; no mail engine or external AI research")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			writeStatus(false)
			return
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(directory, "stop")); err == nil {
				writeStatus(false)
				return
			}
			writeStatus(true)
		}
	}
}
