package brokerhttp

import (
	"context"
	"net"
	"testing"
)

func TestAmandaSubmissionBroker(t *testing.T) {
	token := configureSMTP(t)
	const general = "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED"
	const cohort = "OKWHIP_AB_TEST_RECIPIENTS"
	t.Setenv(general, "false")
	t.Setenv(cohort, "")
	t.Setenv(amandaSwitch, "true")
	t.Setenv(aliMailSwitch, "true")

	// The same Ali SMTP endpoint serves login probes, but an upgrade signed
	// for a probe cannot authorize submission (the wrong-route test).
	runMailProof(t, token, aliSubmitRoute, dialAmanda)
	never := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected broker request")
		return nil, nil
	}
	blocked := func(op testMailOperation, network, target string) {
		t.Helper()
		if c, err := op(context.Background(), network, target, never); c != nil || err != ErrBroker {
			t.Fatal("invalid Amanda route accepted")
		}
	}
	blocked(dialAmanda, "udp", aliSMTP)
	for _, target := range []string{smtpTarget, aliIMAP, "smtp.qiye.aliyun.com:587", "smtp.qiye.aliyun.com.example:465", "127.0.0.1:465"} {
		blocked(dialAmanda, "tcp", target)
	}
	for _, v := range []struct{ key, value string }{
		{amandaSwitch, ""}, {aliMailSwitch, "false"}, {smtpSwitch, "false"}, {smtpSecret, ""},
		{cohort, "locked"}, {general, "true"}, {"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false"},
	} {
		t.Run(v.key, func(t *testing.T) {
			t.Setenv(v.key, v.value)
			blocked(dialAmanda, "tcp", aliSMTP)
		})
	}
	t.Setenv(general, "true")
	blocked(dialOutreach, "tcp", aliSMTP)
	blocked(dialOutreach, "tcp", smtpTarget)
}
