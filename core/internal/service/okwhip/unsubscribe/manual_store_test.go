package unsubscribe

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestU2ManualExactEmailIPLimitsAndRepeatSuccess(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	s.now = func() time.Time { return now }
	for _, email := range []string{"example.invalid", "@example.invalid", "Name <person@example.invalid>"} {
		if _, err := s.Manual(ctx, email, "198.51.100.3:44", nil); err == nil || IsUnavailable(err) {
			t.Fatal("manual domain/display name accepted", err)
		}
	}
	if _, err := s.Manual(ctx, "person@example.invalid", "untrusted-forwarded-value", nil); err == nil {
		t.Fatal("invalid actual remote IP accepted")
	}
	for i := 0; i < 10; i++ {
		_, err := s.Manual(ctx, fmt.Sprintf("person%d@example.invalid", i), "[::ffff:198.51.100.3]:44", nil)
		if err != nil {
			t.Fatal("early IP quota", i, err)
		}
	}
	var limited *RateLimitError
	if _, err := s.Manual(ctx, "over-limit@example.invalid", "198.51.100.3:55", nil); !errors.As(err, &limited) {
		t.Fatal("actual IP quota bypassed", err)
	}
	if count(t, s, "okwhip_suppressions") != 10 || count(t, s, "okwhip_unsubscribe_audit") != 10 {
		t.Fatal("rate-limited request partially committed")
	}
	for i := 0; i < 8; i++ {
		result, err := s.Manual(ctx, " PERSON0@EXAMPLE.INVALID ", "198.51.100.3:66", nil)
		if err != nil || !result.Existing {
			t.Fatal("repeat active suppression consumed quota", result, err)
		}
	}
	now = now.Add(time.Minute)
	if _, err := s.Manual(ctx, "next-minute@example.invalid", "198.51.100.3:44", nil); err != nil {
		t.Fatal("IP window did not reset", err)
	}
}

func TestU2ManualNormalizedEmailDailyQuotaAndTokenExemption(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(24 * time.Hour)
	s.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		email := "person@example.invalid"
		if i%2 == 0 {
			email = " PERSON@EXAMPLE.INVALID "
		}
		if _, err := s.Manual(ctx, email, fmt.Sprintf("198.51.100.%d:44", i+1), nil); err != nil {
			t.Fatal("early email quota", err)
		}
		exec(t, s.DB, `DELETE FROM okwhip_suppressions WHERE kind='email' AND value='person@example.invalid'`)
	}
	var limited *RateLimitError
	if _, err := s.Manual(ctx, "person@example.invalid", "198.51.100.9:44", nil); !errors.As(err, &limited) {
		t.Fatal("normalized daily quota bypassed", err)
	}
	link, err := s.Issue(ctx, Reference{Recipient: "person@example.invalid", GroupID: 7, TaskID: 11, Provenance: "campaign"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consume(ctx, link.Token, nil); err != nil {
		t.Fatal("valid token subject to manual quota", err)
	}
	exec(t, s.DB, `DELETE FROM okwhip_suppressions WHERE kind='email' AND value='person@example.invalid'`)
	now = now.Add(24 * time.Hour)
	if _, err := s.Manual(ctx, "person@example.invalid", "198.51.100.9:44", nil); err != nil {
		t.Fatal("email window did not reset", err)
	}
}

func TestU2ManualCallbackKeepsOriginalBytesAndRollsBackLimits(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	_, err := s.Manual(ctx, " Original@Example.Invalid ", "198.51.100.9:44", func(ctx context.Context, tx gdb.TX, ref Reference) error {
		if ref.Recipient != " Original@Example.Invalid " || ref.GroupID != 0 {
			t.Fatal("manual callback lost input identity", ref)
		}
		return errors.New("synthetic contact capture failure")
	})
	if !IsUnavailable(err) || count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 || count(t, s, "okwhip_unsubscribe_limits") != 0 {
		t.Fatal("failed callback committed policy/audit/rate", err)
	}
	for _, env := range []string{"BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(env, "false")
	}
	if _, err := s.Manual(ctx, " Original@Example.Invalid ", "198.51.100.9:44", nil); err != nil {
		t.Fatal("manual acceptance required flags", err)
	}
}

func TestU2LegacySameTransactionAndMissingTokenProbe(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	if exists, err := s.HasTokenStorage(ctx); err != nil || !exists {
		t.Fatal("existing storage probe", exists, err)
	}
	exec(t, s.DB, `DROP TABLE okwhip_unsubscribe_tokens`)
	if exists, err := s.HasTokenStorage(ctx); err != nil || exists {
		t.Fatal("missing storage probe", exists, err)
	}
	ref := Reference{Recipient: "legacy@example.invalid", GroupID: 7, Provenance: "legacy_jwt"}
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := ApplyLegacyTx(ctx, tx, ref, nil); err != nil {
			return err
		}
		return errors.New("synthetic legacy rollback")
	})
	if err == nil || count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 {
		t.Fatal("legacy opened nested transaction", err)
	}
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { _, err := s.ApplyLegacyTx(ctx, tx, ref, nil); return err })
	if err != nil || count(t, s, "okwhip_suppressions") != 1 {
		t.Fatal("verified legacy could not suppress with token storage missing", err)
	}
	if exists, err := New(nil).HasTokenStorage(ctx); !IsUnavailable(err) || exists {
		t.Fatal("DB outage claimed definitively missing storage", exists, err)
	}
}
