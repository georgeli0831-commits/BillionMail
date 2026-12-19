package outreachpolicy

import (
	"testing"
	"time"
)

func TestAmandaLimitCapsAndDates(t *testing.T) {
	first := time.Date(2026, 1, 1, 23, 59, 30, 0, time.UTC)
	if got := AmandaLimit(0, first, []int{50, 50, 50, 50, 50}); got != 5 {
		t.Fatal("first send must use the initial cap")
	}
	for i, want := range []int{5, 10, 15, 25, 40} {
		at := first.Truncate(24*time.Hour).AddDate(0, 0, 7*i).Add(time.Hour*24 - time.Second)
		if got := AmandaLimit(first.Unix(), at, []int{50, 50, 50, 50, 50}); got != want {
			t.Fatalf("week %d has limit %d", i+1, got)
		}
		if got := AmandaLimit(first.Unix(), at, []int{1, 1, 1, 1, 1}); got != 1 {
			t.Fatal("ignored a lower mailbox limit")
		}
	}
	if AmandaLimit(first.Unix(), first.Add(-time.Second), DefaultLimits()) != 0 {
		t.Fatal("future activation permitted")
	}
}
