// Package outboundpolicy is the process-wide mail boundary for console mode.
// It is separate from recipient suppression, model API access and unsubscribe
// acceptance. A blocked operation must not be recorded as a failed/sent message.
package outboundpolicy

import (
	"errors"
	"os"
	"sync/atomic"
)

const EnvDeliveryEnabled = "BILLIONMAIL_MAIL_DELIVERY_ENABLED"

// EnvHTTPSPermitted is the deployment ceiling for the owner-controlled HTTPS
// provider (okwhip modification, 2026-12-01). It never opens SMTP, Postfix or
// any SMTP port: EnvDeliveryEnabled alone governs those and stays false in
// production. With the ceiling set, messages still go nowhere until the owner
// switches the provider on in the console with a key and allowed domains.
const EnvHTTPSPermitted = "BILLIONMAIL_MAIL_HTTPS_PERMITTED"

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

// HTTPSPermitted is literal like Enabled: only the exact value "true" counts.
func HTTPSPermitted() bool { return os.Getenv(EnvHTTPSPermitted) == "true" }

var httpsRoute atomic.Value // func() bool

// SetHTTPSRoute registers the owner's provider switch. Only the mail provider
// package calls it; an unregistered route counts as off.
func SetHTTPSRoute(active func() bool) { httpsRoute.Store(active) }

// HTTPSRouteActive reports whether a message would be handed to the HTTPS
// provider: deployment ceiling set and owner switch on.
func HTTPSRouteActive() bool {
	if !HTTPSPermitted() {
		return false
	}
	active, _ := httpsRoute.Load().(func() bool)
	return active != nil && active()
}

// MessagesEnabled gates message-level work (creating, queueing and dispatching
// mail). It is true for the legacy SMTP mode or for an active HTTPS route.
// SMTP connections, AUTH, Postfix and relay checks keep using Require/Enabled.
func MessagesEnabled() bool { return Enabled() || HTTPSRouteActive() }

// RequireMessages is the message-level counterpart of Require.
func RequireMessages() error {
	if !MessagesEnabled() {
		return &DisabledError{}
	}
	return nil
}

// RequireHTTPS gates the HTTPS provider request itself: the legacy flag or the
// HTTPS ceiling. The owner switch is checked by the provider configuration.
func RequireHTTPS() error {
	if !Enabled() && !HTTPSPermitted() {
		return &DisabledError{}
	}
	return nil
}

func IsDisabled(err error) bool {
	var disabled *DisabledError
	return errors.As(err, &disabled)
}
