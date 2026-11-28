package okwhip_unsubscribe_test

import (
	"fmt"
	"net/url"
	"testing"
)

func TestPublicManualIPLimitIgnoresForwardedHeader(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 11; i++ {
		body := "manual=yes&email=" + url.QueryEscape(fmt.Sprintf("limited-%d@example.invalid", i))
		status, _, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", body)
		want := 200
		if i == 10 {
			want = 429
		}
		if status != want {
			t.Fatalf("request %d status=%d want=%d", i, status, want)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 10 {
		t.Fatal("IP quota accepted excess")
	}
}
func TestPublicManualNormalizedEmailDailyLimit(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 6; i++ {
		f.exec(t, `DELETE FROM okwhip_suppressions`)
		status, _, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "manual=yes&email=Same%40Example.Invalid")
		want := 200
		if i == 5 {
			want = 429
		}
		if status != want {
			t.Fatalf("request %d status=%d want=%d", i, status, want)
		}
	}
}
