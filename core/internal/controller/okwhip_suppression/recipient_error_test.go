package okwhip_suppression

import (
	"errors"
	"fmt"
	"testing"

	"billionmail-core/internal/service/okwhip/suppression"
)

func TestU1RecipientErrorResponseMapping(t *testing.T) {
	for _, test := range []struct {
		err  error
		code int
	}{
		{&suppression.RecipientError{Recipient: "用户@example.invalid", Reason: "ASCII local part required"}, 1003},
		{fmt.Errorf("wrapped: %w", &suppression.RecipientError{Recipient: "bad@@example.invalid", Reason: "invalid email address"}), 1003},
		{&suppression.ValidationError{Message: "invalid administrative input"}, 1003},
		{&suppression.LookupError{Err: errors.New("synthetic database failure")}, 1005},
	} {
		result := response(nil, test.err)
		if result.Code != test.code || result.Success {
			t.Fatalf("wrong error mapping: %+v", result)
		}
	}
}
