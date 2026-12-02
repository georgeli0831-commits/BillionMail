package bulkmail

import "billionmail-core/internal/service/okwhip/suppression"

const (
	StatusInvalid     = "invalid"
	StatusBlocked     = "blocked"
	StatusAlreadySent = "already_sent"
	StatusReview      = "review"
	StatusEligible    = "eligible"
)

// Input contains findings for one explicit recipient within the chosen send scope.
// The caller must resolve authoritative history, suppression and email consent
// before assessing a recipient. An unsuccessful lookup is not an empty result.
type Input struct {
	Email            string
	Blocked          bool
	PositiveSend     bool
	PendingOrUnknown bool
	HasEmailOptIn    bool
}

type Assessment struct {
	// Email is a normalized lookup key. Preserve the original delivery address.
	Email  string `json:"email"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// Assess classifies a recipient for preview. A match in the positive send
// records is meaningful; absence of a match does not prove a first contact.
func Assess(input Input) Assessment {
	email, err := suppression.Normalize("email", input.Email)
	if err != nil {
		return Assessment{Status: StatusInvalid, Reason: "invalid_email"}
	}
	result := Assessment{Email: email}
	switch {
	case input.Blocked:
		result.Status, result.Reason = StatusBlocked, "suppressed"
	case input.PositiveSend:
		result.Status, result.Reason = StatusAlreadySent, "positive_send_evidence"
	case input.PendingOrUnknown:
		result.Status, result.Reason = StatusReview, "pending_or_unknown_send"
	case !input.HasEmailOptIn:
		result.Status, result.Reason = StatusReview, "missing_email_opt_in"
	default:
		result.Status, result.Reason = StatusEligible, "opt_in_without_matching_send"
	}
	return result
}
