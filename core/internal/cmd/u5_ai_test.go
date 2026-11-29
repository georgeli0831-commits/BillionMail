package cmd

import (
	"context"
	"testing"
)

func TestAIDisabledStartsNoWorkerOrDatabase(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", value)
		stop, err := startSourcingAI(context.Background())
		if err != nil || stop == nil {
			t.Fatal("disabled AI accessed worker/database dependencies")
		}
		stop()
	}
}
