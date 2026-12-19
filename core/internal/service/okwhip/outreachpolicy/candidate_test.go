package outreachpolicy

import (
	"errors"
	"testing"
	"time"
)

func TestCandidateEvidence(t *testing.T) {
	valid := Candidate{Basis: PublicBusinessContact, Email: "Orders@West.Example.com", Country: "US", State: "CA",
		Category: "Food service distributor", SourceURL: "https://www.example.com/contact", Verified: true}
	domain, err := Validate(valid)
	if err != nil || domain != "example.com" {
		t.Fatalf("expected company registry key, got %q %v", domain, err)
	}
	for _, bad := range []struct {
		name   string
		edit   func(c *Candidate)
		reason error
	}{
		{"basis", func(c *Candidate) { c.Basis = "opt_in" }, ErrEvidence},
		{"not checked", func(c *Candidate) { c.Verified = false }, ErrEvidence},
		{"suppressed", func(c *Candidate) { c.Suppressed = true }, ErrSuppressed},
		{"foreign", func(c *Candidate) { c.Country = "CA" }, ErrBusiness},
		{"unknown country", func(c *Candidate) { c.Country = "" }, ErrBusiness},
	} {
		t.Run(bad.name, func(t *testing.T) {
			c := valid
			bad.edit(&c)
			if key, e := Validate(c); key != "" || !errors.Is(e, bad.reason) {
				t.Fatalf("unexpected gate %q %v", key, e)
			}
		})
	}
	for _, host := range []string{"gmail.com", "googlemail.com", "qq.com", "163.com", "yahoo.com", "YAHOO.co.uk", "aol.com", "icloud.com",
		"hotmail.com", "outlook.com", "x.gmail.com", "proton.me", "me.com", "live.com", "localhost", "127.0.0.1", "com", "example.com."} {
		c := valid
		c.Email = "team@" + host
		if _, e := Validate(c); !errors.Is(e, ErrBusiness) {
			t.Errorf("%q did not fail business gate: %v", host, e)
		}
	}
	for _, source := range []string{"", "/contact", "mailto:sales@example.com", "javascript:x", "https://user@example.com",
		"https://localhost:8080", "http://127.0.0.1/", "http://[::1]/", "https://example.com:2525",
		"https://example.com/a b", "https://example.com\\other", "http://internal", "https://.com/"} {
		c := valid
		c.SourceURL = source
		if _, e := Validate(c); !errors.Is(e, ErrEvidence) {
			t.Errorf("%q did not fail source gate: %v", source, e)
		}
	}
	for _, category := range []string{"", "unknown", "烟店", "电子烟店", "娱乐用途", "Tobacco", "SMOKE_SHOP", "Vape shop", "VapeShop", "Smoke-Shop",
		"restaurant & vape store", "e-cigarette retailer", "Headshop", "SmokeShop", "Recreational", "ＶＡＰＥ"} {
		c := valid
		c.Category = category
		if _, e := Validate(c); !errors.Is(e, ErrCategory) {
			t.Errorf("%q did not fail category gate: %v", category, e)
		}
	}
}

func TestCompanyLockUsesRegisteredDomain(t *testing.T) {
	at := time.Date(2026, 3, 1, 14, 0, 0, 0, time.UTC)
	end := at.Add(30 * 24 * time.Hour)
	const first = "orders@west.example.com"
	const next = "sales@us.example.com"
	for _, tc := range []struct {
		email, previous string
		when, now       time.Time
		ok              bool
	}{
		{first, "", time.Time{}, at, true},
		{first, "Orders@West.Example.com", at, at.Add(24 * time.Hour), true},
		{next, first, at, end.Add(-time.Nanosecond), false},
		{next, first, at, end, true},
		{next, "", at, end, false},
		{next, first, time.Time{}, end, false},
		{next, first, end, at, false},
		{next, "sales@example.net", at, end, false},
	} {
		if got := CheckDomain(tc.email, tc.previous, tc.when, tc.now) == nil; got != tc.ok {
			t.Errorf("unexpected domain check for %+v", tc)
		}
	}
}
