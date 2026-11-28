package batch_mail

import (
	"strings"
	"testing"

	"billionmail-core/internal/service/mail_service"
)

func TestU2TemplatePreviewUsesOnlyInertURL(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	// Intentionally no storage/origin/signing configuration: previews must not
	// call either live token issuer or the legacy JWT generator.
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "")
	url := testEmailUnsubscribeURL("Original@Example.invalid", 1)
	if url != "https://unsubscribe-preview.invalid/preview" || strings.Contains(url, "token=") || strings.Contains(url, "jwt=") {
		t.Fatal("preview created an actionable unsubscribe link")
	}
	message := mail_service.NewMessage("preview", `<a href="`+url+`">Unsubscribe</a>`)
	if message.Headers["List-Unsubscribe"] != "" || message.Headers["List-Unsubscribe-Post"] != "" {
		t.Fatal("template preview acquired one-click headers")
	}
}
