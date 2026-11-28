package mail_service

import (
	"context"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/frame/g"
)

// SendWithContext protects prospect-facing Go mail. Send remains the explicit
// exemption for unsubscribe confirmations and operational administrator alerts.
// Each lookup has a deadline; no suppression transaction spans SMTP I/O.
func (e *EmailSender) SendWithContext(ctx context.Context, message Message, recipients []string) error {
	if !suppression.Enabled() {
		return e.Send(message, recipients)
	}
	guard := func() error {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		for _, recipient := range recipients {
			if err := suppression.Check(lookupCtx, g.DB(), recipient); err != nil {
				return err
			}
		}
		return nil
	}
	return e.sendWithGuard(message, recipients, guard)
}
