package outreach

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAmandaAIMessages(t *testing.T) {
	ctx := context.Background()
	in := AmandaAIDraftInput{"intro", "en", "short", "general", true}
	calls := 0
	fake := func(ctx context.Context, supplier, model, system, input string) (string, error) {
		calls++
		if supplier != "deepseek" || model != "test" || system != mailSystem || strings.Contains(input, "@") || !strings.Contains(input, "business buyer") {
			t.Fatal("outbound contract")
		}
		return `{"subject":"Quick question","body":"Does {{company}} need a product sheet?"}`, nil
	}
	out, err := generateCopy(ctx, "test", in, fake)
	if err != nil || out.Subject != "Quick question" || out.Body != "Hi {{contact}},\n\nDoes {{company}} need a product sheet?" || calls != 1 {
		t.Fatal("draft generation", err)
	}
	for _, bad := range []AmandaAIDraftInput{{"intro", "en", "short", "general", false}, {"buyer@example.invalid", "en", "short", "general", true}, {"intro", "hidden", "short", "general", true}, {"intro", "en", "body", "general", true}, {"intro", "en", "short", "name", true}} {
		if _, err = generateCopy(ctx, "test", bad, fake); !errors.Is(err, ErrRequest) || calls != 1 {
			t.Fatal("untrusted input submitted")
		}
	}
	for _, raw := range []string{`{"body":"{{company}}"}`, `{"body":"X","subject":"S"}`, `{"body":"{{company}}<p>Text","subject":"S"}`, `{"body":"{{company}} {{address}}","subject":"S"}`, `{"body":"{{company}}","subject":"S","subject":"S2"}`, `{"body":"{{company}}","subject":"hello\r\nCc: evil"}`, `{"body":"{{company}}","subject":"S","dispatch":true}`, `{"body":"{{company}} user@example.invalid","subject":"S"}`} {
		if _, err := generateCopy(ctx, "test", in, func(context.Context, string, string, string, string) (string, error) { return raw, nil }); !errors.Is(err, ErrAIDraft) {
			t.Fatal("unsafe AI output accepted")
		}
	}
	if _, err := AmandaAIDraft(ctx, nil, 0, in); err == nil {
		t.Fatal("unauthenticated generation")
	}
}
