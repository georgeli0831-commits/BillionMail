package outreachpolicy

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"time"
	_ "time/tzdata" // Keep local-time checks available in a minimal runtime image.
)

const MaxDaily = 50

func DefaultLimits() []int { return []int{5, 10, 15, 25, 40} }

func ValidateLimits(limits []int) error {
	if len(limits) == 5 {
		for _, n := range limits {
			if n < 0 || n > MaxDaily {
				return errors.New("每档每日限额必须为 0 到 50")
			}
		}
		return nil
	}
	return errors.New("请填写五个阶段的每日限额")
}

// DailyLimit uses the UTC date of activation as day one, just like the
// dispatch ledger's UTC counter. Invalid configuration closes the gate.
func DailyLimit(activated, now time.Time, limits []int) int {
	if limits == nil {
		limits = DefaultLimits()
	}
	if activated.IsZero() || now.Before(activated) || ValidateLimits(limits) != nil {
		return 0
	}
	age := now.UTC().Truncate(24 * time.Hour).Sub(activated.UTC().Truncate(24 * time.Hour))
	return limits[min(int(age/(7*24*time.Hour)), 4)]
}

// AmandaLimit starts on the first durable attempt. A mailbox setting can
// lower but never increase the conservative per-week ceiling.
func AmandaLimit(first int64, now time.Time, limits []int) int {
	activated := now
	if first != 0 {
		activated = time.Unix(first, 0)
	}
	return min(DailyLimit(activated, now, limits), DailyLimit(activated, now, DefaultLimits()))
}

// NextMailbox returns a zero-based index, or -1 if none is eligible. Set
// last=-1 before the first contact. The caller supplies current availability,
// including remaining quota for initial messages and follow-ups combined.
func NextMailbox(last int, available []bool) int {
	if last < -1 || last >= len(available) {
		return -1
	}
	for i := 1; i <= len(available); i++ {
		j := (last + i) % len(available)
		if available[j] {
			return j
		}
	}
	return -1
}

// Interval is sampled once per reservation and must be stored across workers.
func Interval() (time.Duration, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(121))
	if err != nil {
		return 0, err
	}
	return time.Duration(120+n.Int64()) * time.Second, nil
}

func zone(name string) *time.Location {
	// All names are static and the runtime embeds tzdata.
	z, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return z
}

var (
	eastern  = zone("America/New_York")
	central  = zone("America/Chicago")
	mountain = zone("America/Denver")
	pacific  = zone("America/Los_Angeles")
	phoenix  = zone("America/Phoenix")
	alaska   = zone("America/Anchorage")
	aleutian = zone("America/Adak")
	hawaii   = zone("Pacific/Honolulu")
)

// Split states use the intersection of both windows when no city is
// available. Eastern time applies to eastern and unrecognized states.
func stateZones(state string) (primary, secondary *time.Location) {
	switch strings.ToUpper(strings.Join(strings.Fields(state), " ")) {
	case "AK", "ALASKA":
		return alaska, aleutian
	case "HI", "HAWAII":
		return hawaii, nil
	case "AZ", "ARIZONA":
		return phoenix, mountain
	case "CA", "CALIFORNIA", "WA", "WASHINGTON":
		return pacific, nil
	case "OR", "OREGON", "ID", "IDAHO", "NV", "NEVADA":
		return pacific, mountain
	case "CO", "COLORADO", "MT", "MONTANA", "NM", "NEW MEXICO", "UT", "UTAH", "WY", "WYOMING":
		return mountain, nil
	case "KS", "KANSAS", "NE", "NEBRASKA", "ND", "NORTH DAKOTA", "SD", "SOUTH DAKOTA", "TX", "TEXAS":
		return central, mountain
	case "AL", "ALABAMA", "AR", "ARKANSAS", "IL", "ILLINOIS", "IA", "IOWA", "LA", "LOUISIANA",
		"MN", "MINNESOTA", "MS", "MISSISSIPPI", "MO", "MISSOURI", "OK", "OKLAHOMA", "WI", "WISCONSIN":
		return central, nil
	case "FL", "FLORIDA", "IN", "INDIANA", "KY", "KENTUCKY", "MI", "MICHIGAN", "TN", "TENNESSEE":
		return eastern, central
	default:
		return eastern, nil
	}
}

func weekday(t time.Time) bool { return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday }

func inWindow(t time.Time) bool { return weekday(t) && t.Hour() >= 8 && t.Hour() < 17 }

// Window uses local Monday–Friday, 08:00 inclusive and 17:00 exclusive.
func Window(state string, now time.Time) bool {
	a, b := stateZones(state)
	return !now.IsZero() && inWindow(now.In(a)) && (b == nil || inWindow(now.In(b)))
}

type Sequence struct {
	Sent                                       int
	FirstAt, LastAt                            time.Time
	Replied, Unsubscribed, Bounced, Complained bool
}

func date(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// Due treats the initial contact as day zero. Follow-ups become eligible on
// the third and seventh subsequent local weekdays. A late first follow-up
// never causes a second contact on the same date.
func (s Sequence) Due(state string, now time.Time) bool {
	if s.Sent < 0 || s.Sent >= 3 || s.Replied || s.Unsubscribed || s.Bounced || s.Complained || !Window(state, now) {
		return false
	}
	if s.Sent == 0 {
		return s.FirstAt.IsZero() && s.LastAt.IsZero()
	}
	if s.FirstAt.IsZero() || s.LastAt.Before(s.FirstAt) || (s.Sent == 1 && !s.LastAt.Equal(s.FirstAt)) {
		return false
	}
	loc, _ := stateZones(state)
	today := date(now.In(loc))
	if !date(s.LastAt.In(loc)).Before(today) {
		return false
	}
	due := date(s.FirstAt.In(loc))
	days := 3
	if s.Sent == 2 {
		days = 7
	}
	for days > 0 {
		due = due.AddDate(0, 0, 1)
		if weekday(due) {
			days--
		}
	}
	return !today.Before(due)
}
