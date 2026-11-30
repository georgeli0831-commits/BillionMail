// Package outboundpolicy is the process-wide mail boundary for console mode.
// It is separate from recipient suppression, model API access and unsubscribe
// acceptance. A blocked operation must not be recorded as a failed/sent message.
package outboundpolicy

import (
	"errors"
	"os"
)

const EnvDeliveryEnabled = "BILLIONMAIL_MAIL_DELIVERY_ENABLED"

// DisabledError identifies work that was not accepted or attempted. In-flight
// queues must preserve pending state when this error is returned.
type DisabledError struct{}

func (*DisabledError) Error() string {
	return "当前处于禁发模式，邮件发送与 SMTP 连接已停用"
}

// Enabled is deliberately literal: missing, malformed, whitespace and alternate
// truth values all remain blocked. No HTTP, database or UI setting changes it.
// This application gate does not replace the console's kernel egress boundary.
func Enabled() bool { return os.Getenv(EnvDeliveryEnabled) == "true" }

// Require must run before credentials, network access or send-related writes.
func Require() error {
	if !Enabled() {
		return &DisabledError{}
	}
	return nil
}

func IsDisabled(err error) bool {
	var disabled *DisabledError
	return errors.As(err, &disabled)
}
