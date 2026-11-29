package cmd

import (
	"context"
	"testing"
)

func TestSearchDisabledStartsNoWorkerOrDatabase(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", value)
		stop, err := startSourcingSearch(context.Background())
		if err != nil || stop == nil {
			t.Fatal("disabled search required worker dependencies")
		}
		stop()
	}
}
