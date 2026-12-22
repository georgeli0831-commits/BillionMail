package brokerhttp

import (
	"context"
	"net"
	"os"
	"time"
)

const (
	directMailSwitch = "BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED"
	directMailSMTP   = "smtpdm.aliyun.com:465"
)

var directMailRoute = mailRoute{directMailSMTP, "/v1/directmail-submit", "okwhip-directmail-submit-v1"}

// DialDirectMail allows one signed, fixed Hangzhou submission route only.
// It cannot be used for an AliMail login check, IMAP, or ordinary Amanda.
func DialDirectMail(ctx context.Context, network, address string) (net.Conn, error) {
	return dialDirectMail(ctx, network, address, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}
func dialDirectMail(ctx context.Context, network, address string, dial mailDial) (net.Conn, error) {
	if address != directMailSMTP || os.Getenv(directMailSwitch) != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") != "production-v1" ||
		os.Getenv(amandaSwitch) != "true" || os.Getenv(aliMailSwitch) != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_ENABLED") == "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE") != "" || os.Getenv("OKWHIP_AB_TEST_RECIPIENTS") != "" {
		return nil, ErrBroker
	}
	return directMailRoute.open(ctx, network, dial)
}
