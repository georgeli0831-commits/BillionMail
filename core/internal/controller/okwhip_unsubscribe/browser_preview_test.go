package okwhip_unsubscribe_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Explicit long-lived browser fixture; excluded from ordinary automated tests.
// Use the shared PG lease and create the stop file for normal schema cleanup.
func TestU2PublicBrowserPreview(t *testing.T) {
	if os.Getenv("U2_BROWSER_PREVIEW") != "true" {
		t.Skip("manual synthetic browser fixture only")
	}
	directory := os.Getenv("U2_BROWSER_ARTIFACT_DIR")
	if directory == "" {
		t.Fatal("set a private browser artifact directory")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES
 ('preview-browser@example.invalid',1,1),('preview-browser@example.invalid',2,1),
 ('preview-manual@example.invalid',1,1),('preview-manual@example.invalid',2,1)`)
	link := f.issue(t, "preview-browser@example.invalid", 1)
	expired := f.issue(t, "preview-expiry@example.invalid", 1)
	hash := sha256.Sum256([]byte(expired.Token))
	f.exec(t, `UPDATE okwhip_unsubscribe_tokens SET expires_at=? WHERE token_hash=?`,
		time.Now().Add(-time.Hour).Unix(), hex.EncodeToString(hash[:]))
	metadata := map[string]string{
		"origin":       f.origin,
		"confirm_url":  f.origin + "/api/okwhip/unsubscribe?token=" + link.Token,
		"expired_url":  f.origin + "/api/okwhip/unsubscribe?token=" + expired.Token,
		"unknown_url":  f.origin + "/api/okwhip/unsubscribe?token=" + strings.Repeat("x", 43),
		"manual_email": "preview-manual@example.invalid",
	}
	raw, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(directory, "browser-private.json")
	if err = os.WriteFile(manifest, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(manifest)
		stats := map[string]int{
			"global_rules":             f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`),
			"public_audits":            f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`),
			"token_group_inactive":     f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE email='preview-browser@example.invalid' AND group_id=1 AND active=0`),
			"token_other_group_active": f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE email='preview-browser@example.invalid' AND group_id=2 AND active=1`),
			"manual_groups_inactive":   f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE email='preview-manual@example.invalid' AND active=0`),
		}
		data, _ := json.MarshalIndent(stats, "", "  ")
		_ = os.WriteFile(filepath.Join(directory, "browser-pg-results.json"), data, 0600)
	})
	t.Log("Synthetic .invalid preview ready; private manifest written; no SMTP")
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(filepath.Join(directory, "stop-browser-preview")); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Log("Browser fixture timed out; cleaning up its isolated schema")
}
