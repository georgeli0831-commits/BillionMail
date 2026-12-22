package brokerhttp

import (
	"context"
	"net"
	"testing"
)

func TestDirectMailSubmissionBroker(t *testing.T) {
	token := configureSMTP(t)
	const profile = "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE"
	const general = "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED"
	const cohort = "OKWHIP_AB_TEST_RECIPIENTS"
	const scope = "BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE"
	for key, value := range map[string]string{general: "false", cohort: "", scope: "", amandaSwitch: "true", aliMailSwitch: "true", profile: "production-v1", directMailSwitch: "true"} {
		t.Setenv(key, value)
	}
	runMailProof(t, token, directMailRoute, dialDirectMail)
	never := func(context.Context, string, string) (net.Conn, error) { t.Fatal("unexpected dial"); return nil, nil }
	blocked := func(op testMailOperation, network, target string) {
		t.Helper()
		if c, err := op(context.Background(), network, target, never); c != nil || err != ErrBroker {
			t.Fatal("unapproved route")
		}
	}
	for _, target := range []string{aliSMTP, aliIMAP, smtpTarget, "smtpdm.aliyun.com:25", "smtpdm.aliyun.com:80", "smtpdm.aliyun.com.invalid:465", "127.0.0.1:465"} {
		blocked(dialDirectMail, "tcp", target)
	}
	blocked(dialDirectMail, "udp", directMailSMTP)
	blocked(dialAmanda, "tcp", directMailSMTP)
	blocked(dialMailbox, "tcp", directMailSMTP)
	blocked(dialOutreach, "tcp", directMailSMTP)
	for key, value := range map[string]string{directMailSwitch: "", amandaSwitch: "false", aliMailSwitch: "", smtpSecret: "", smtpSwitch: "false", profile: "local", general: "true", cohort: "abc", scope: "test", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED": "false"} {
		t.Run(key, func(t *testing.T) { t.Setenv(key, value); blocked(dialDirectMail, "tcp", directMailSMTP) })
	}
}
