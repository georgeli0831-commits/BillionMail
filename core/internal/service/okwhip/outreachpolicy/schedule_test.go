package outreachpolicy

import (
	"testing"
	"time"
)

func TestThirtyDayWarmup(t *testing.T) {
	// Monday, including the spring DST change. Both mailboxes share one
	// interval clock. Every third reservation represents a follow-up.
	start := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	last := -1
	total := [2]int{}
	followups := 0
	for day := 0; day < 30; day++ {
		today := start.AddDate(0, 0, day)
		used := [2]int{}
		limit := DailyLimit(start, today, nil)
		want := [5]int{5, 10, 15, 25, 40}[day/7]
		if limit != want {
			t.Fatalf("day %d allowance %d, want %d", day+1, limit, want)
		}
		if day%7 >= 5 {
			want = 0
		}
		for now := today.Add(11 * time.Hour); now.Before(today.Add(22 * time.Hour)); {
			s := Sequence{}
			if (used[0]+used[1])%3 == 2 {
				s = Sequence{Sent: 1, FirstAt: now.AddDate(0, 0, -7), LastAt: now.AddDate(0, 0, -7)}
			}
			if !s.Due("NY", now) {
				now = now.Add(time.Minute)
				continue
			}
			sender := NextMailbox(last, []bool{used[0] < limit, used[1] < limit})
			if sender < 0 {
				break
			}
			if last == sender {
				t.Fatal("consecutive reservations used the same mailbox")
			}
			if s.Sent > 0 {
				followups++
			}
			last = sender
			used[sender]++
			total[sender]++
			gap, err := Interval()
			if err != nil || gap < 120*time.Second || gap > 240*time.Second {
				t.Fatalf("interval %v %v", gap, err)
			}
			now = now.Add(gap)
		}
		if used != [2]int{want, want} {
			t.Fatalf("day %d: sent %v, want %d per sender", day+1, used, want)
		}
	}
	if total != [2]int{355, 355} || followups == 0 {
		t.Fatalf("unexpected reservation totals %v follow-ups %d", total, followups)
	}
}

func TestLimitsAndRotation(t *testing.T) {
	at := time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC)
	custom := []int{0, 1, 2, 3, 50}
	if DailyLimit(at, at, custom) != 0 || DailyLimit(at, at.AddDate(0, 0, 28), custom) != 50 ||
		DailyLimit(at, at.Add(6*24*time.Hour+time.Minute), nil) != 10 ||
		DailyLimit(time.Time{}, at, nil) != 0 || DailyLimit(at, at.Add(-time.Minute), nil) != 0 {
		t.Fatal("incorrect activation, date boundary or override")
	}
	for _, invalid := range [][]int{{}, {1, 2, 3, 4}, {1, 2, 3, 4, 5, 6}, {-1, 1, 2, 3, 4}, {1, 2, 3, 4, 51}} {
		if ValidateLimits(invalid) == nil || DailyLimit(at, at, invalid) != 0 {
			t.Fatalf("unsafe limits %v", invalid)
		}
	}
	if NextMailbox(-1, nil) != -1 || NextMailbox(-1, []bool{true, true}) != 0 ||
		NextMailbox(0, []bool{true, false}) != 0 || NextMailbox(1, []bool{false, false}) != -1 {
		t.Fatal("paused mailbox rotation")
	}
}

func TestWindowAndDST(t *testing.T) {
	for _, tc := range []struct {
		state, instant string
		want           bool
	}{
		{"NY", "2026-03-06T12:59:59Z", false},
		{"unknown", "2026-03-06T13:00:00Z", true},
		{"NY", "2026-03-08T13:00:00Z", false},
		{"NY", "2026-03-09T12:00:00Z", true},
		{"CA", "2026-03-09T12:00:00Z", false},
		{"California", "2026-03-09T15:00:00Z", true},
		{"CA", "2026-03-10T00:00:00Z", false},
		{"Illinois", "2026-03-09T13:00:00Z", true},
		{"TX", "2026-03-09T13:00:00Z", false},
		{"TX", "2026-03-09T14:00:00Z", true},
		{"AZ", "2026-03-09T14:00:00Z", false},
		{"HI", "2026-03-09T18:00:00Z", true},
	} {
		now, e := time.Parse(time.RFC3339, tc.instant)
		if e != nil || Window(tc.state, now) != tc.want {
			t.Errorf("unexpected window %+v", tc)
		}
	}
}

func TestFollowupsAndStopEvents(t *testing.T) {
	first := time.Date(2026, 3, 6, 15, 0, 0, 0, time.UTC) // Friday, before DST
	day3 := first.AddDate(0, 0, 5)
	day7 := first.AddDate(0, 0, 11)
	s := Sequence{Sent: 1, FirstAt: first, LastAt: first}
	if s.Due("NY", day3.AddDate(0, 0, -1)) || !s.Due("NY", day3) {
		t.Fatal("third weekday boundary")
	}
	for _, stop := range []func(*Sequence){
		func(q *Sequence) { q.Bounced = true }, func(q *Sequence) { q.Complained = true },
		func(q *Sequence) { q.Replied = true }, func(q *Sequence) { q.Unsubscribed = true },
	} {
		q := s
		stop(&q)
		if q.Due("NY", day3) || q.Due("NY", day7) {
			t.Fatal("continued after stop event")
		}
	}
	s.Sent, s.LastAt = 2, day3
	if s.Due("NY", day7.AddDate(0, 0, -1)) || !s.Due("NY", day7) {
		t.Fatal("seventh weekday boundary")
	}
	s.LastAt = day7
	if s.Due("NY", day7.Add(time.Hour)) {
		t.Fatal("late follow-up allowed two contacts in one day")
	}
	s.Sent = 3
	if s.Due("NY", day7.AddDate(0, 0, 1)) {
		t.Fatal("more than three total contacts")
	}
}
