package mailprovider

import "testing"

func TestABTestEnvelopeRestrictsHTTPSUntilExplicitlyRemoved(t *testing.T) {
	const cohort = "one@example.invalid,two@example.invalid,three@example.invalid,four@example.invalid,five@example.invalid"
	t.Setenv(abTestRecipientEnv, cohort)
	for _, tc := range []struct {
		name              string
		campaign, checked bool
		recipients        []string
		allowed           bool
	}{
		{"managed approved address", true, true, []string{"ONE@example.invalid"}, true},
		{"unapproved address", true, true, []string{"six@example.invalid"}, false},
		{"missing dispatch check", true, false, []string{"one@example.invalid"}, false},
		{"manual test", false, true, []string{"one@example.invalid"}, false},
		{"legacy send", false, false, []string{"one@example.invalid"}, false},
		{"mixed envelope", true, true, []string{"one@example.invalid", "two@example.invalid"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed := requireABTestEnvelope(tc.campaign, tc.checked, tc.recipients) == nil
			if allowed != tc.allowed {
				t.Fatalf("allowed=%v, want %v", allowed, tc.allowed)
			}
		})
	}
	t.Setenv(abTestRecipientEnv, cohort+",one@example.invalid")
	if requireABTestEnvelope(true, true, []string{"one@example.invalid"}) == nil {
		t.Fatal("malformed cohort disabled the gate")
	}
	t.Setenv(abTestRecipientEnv, "")
	if err := requireABTestEnvelope(false, false, []string{"ordinary@example.invalid"}); err != nil {
		t.Fatal("ordinary HTTPS sending should retain its normal policy when the gate is off")
	}
}
