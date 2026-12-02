package batch_mail

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestManagedTestContentChecksExactPreviewAndKeepsLogo(t *testing.T) {
	const logo = "https://okwhipwholesale.com/apple-touch-icon.png"
	body := `<img src="` + logo + `" alt="OK Whip"><p>投递测试</p><a href="{{ UnsubscribeURL . }}">preview</a>`
	fingerprint := func(value string) string {
		hash := sha256.Sum256([]byte(value))
		return hex.EncodeToString(hash[:])
	}
	html, code, _ := managedTestContent(body, fingerprint(body))
	if code != 0 || !strings.Contains(html, logo) || !strings.Contains(html, "unsubscribe-preview.invalid") {
		t.Fatalf("approved test content changed more than the placeholder: %d", code)
	}
	if _, code, _ := managedTestContent(body+" ", fingerprint(body)); code != 1006 {
		t.Fatalf("modified content reached send path: %d", code)
	}
	body += "{{ .Name }}"
	if _, code, _ := managedTestContent(body, fingerprint(body)); code != 1003 {
		t.Fatalf("unexpanded variable reached send path: %d", code)
	}
}
