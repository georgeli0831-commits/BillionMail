package mailprovider

import (
	"errors"
	"os"
	"slices"
	"strings"

	"billionmail-core/internal/service/okwhip/suppression"
)

const abTestRecipientEnv = "OKWHIP_AB_TEST_RECIPIENTS"

var errABTestEnvelope = errors.New("本次邮件投递只开放给已审核的五址 A/B 队列")

func ABTestRestricted() bool {
	return os.Getenv(abTestRecipientEnv) != ""
}

func ABTestCohort() ([]string, error) {
	entries := strings.Split(os.Getenv(abTestRecipientEnv), ",")
	if len(entries) != 5 {
		return nil, errABTestEnvelope
	}
	cohort := make([]string, 0, len(entries))
	for _, entry := range entries {
		email, err := suppression.Normalize("email", entry)
		if err != nil || slices.Contains(cohort, email) {
			return nil, errABTestEnvelope
		}
		cohort = append(cohort, email)
	}
	return cohort, nil
}

func requireABTestEnvelope(campaign, checked bool, recipients []string) error {
	if !ABTestRestricted() {
		return nil
	}
	cohort, err := ABTestCohort()
	if err != nil || !campaign || !checked || len(recipients) != 1 {
		return errABTestEnvelope
	}
	address, err := suppression.Normalize("email", recipients[0])
	if err != nil || !slices.Contains(cohort, address) {
		return errABTestEnvelope
	}
	return nil
}
