package bulkmail

import "testing"

func TestAssessRecipient(t *testing.T) {
	const email = "sales@example.invalid"
	tests := []struct {
		name  string
		input Input
		want  Assessment
	}{
		{
			name: "a display address is invalid even if other evidence exists",
			input: Input{Email: "Sales <sales@example.invalid>", Blocked: true,
				PositiveSend: true, PendingOrUnknown: true, HasEmailOptIn: true},
			want: Assessment{Status: StatusInvalid, Reason: "invalid_email"},
		},
		{
			name: "an empty record is invalid",
			want: Assessment{Status: StatusInvalid, Reason: "invalid_email"},
		},
		{
			name: "suppression is decisive even with prior send and opt in",
			input: Input{Email: email, Blocked: true, PositiveSend: true,
				PendingOrUnknown: true, HasEmailOptIn: true},
			want: Assessment{Email: email, Status: StatusBlocked, Reason: "suppressed"},
		},
		{
			name:  "confirmed sending is conclusive even when another attempt is uncertain",
			input: Input{Email: email, PositiveSend: true, PendingOrUnknown: true},
			want:  Assessment{Email: email, Status: StatusAlreadySent, Reason: "positive_send_evidence"},
		},
		{
			name:  "uncertain transmission requires review despite opt in",
			input: Input{Email: email, PendingOrUnknown: true, HasEmailOptIn: true},
			want:  Assessment{Email: email, Status: StatusReview, Reason: "pending_or_unknown_send"},
		},
		{
			name:  "missing records do not imply permission",
			input: Input{Email: email},
			want:  Assessment{Email: email, Status: StatusReview, Reason: "missing_email_opt_in"},
		},
		{
			name:  "existing normalization keeps plus aliases",
			input: Input{Email: " Sales+Catalog@EXAMPLE.Invalid ", HasEmailOptIn: true},
			want: Assessment{Email: "sales+catalog@example.invalid", Status: StatusEligible,
				Reason: "opt_in_without_matching_send"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Assess(test.input); got != test.want {
				t.Fatalf("Assess(%+v) = %+v; want %+v", test.input, got, test.want)
			}
		})
	}
}
