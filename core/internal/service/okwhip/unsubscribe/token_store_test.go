package unsubscribe

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestU2OpaqueTokenHashProvenanceAndReadOnlyLookup(t *testing.T) {
	s := fixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return now }
	link := issue(t, s)
	if len(link.Token) != 43 || link.ExpiresAt.Sub(now) != 365*24*time.Hour || link.URL != "https://mail.example.invalid/api/okwhip/unsubscribe?token="+link.Token {
		t.Fatal("invalid generated link")
	}
	row, err := s.DB.GetOne(context.Background(), `SELECT * FROM okwhip_unsubscribe_tokens`)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(row)
	if strings.Contains(string(encoded), link.Token) || row["token_hash"].String() != hash(link.Token) || row["purpose"].String() != "unsubscribe" {
		t.Fatal("raw token persisted or wrong hash/purpose")
	}
	for repeat := 0; repeat < 2; repeat++ {
		ref, err := s.Lookup(context.Background(), link.Token)
		if err != nil || ref.Recipient != " Synthetic@Example.Invalid " || ref.GroupID != 7 || ref.APITemplateID != 11 || ref.LogID != 17 || ref.ItemID != 19 || ref.Provenance != "api" {
			t.Fatalf("reference changed: %+v %v", ref, err)
		}
	}
	if count(t, s, "okwhip_unsubscribe_tokens") != 1 || count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 {
		t.Fatal("lookup mutated public state")
	}
	other := issue(t, s)
	if link.Token == other.Token {
		t.Fatal("token entropy was reused")
	}
	s.random = func([]byte) (int, error) { return 0, errors.New("synthetic entropy unavailable") }
	if _, err := s.Issue(context.Background(), Reference{Recipient: "safe@example.invalid", GroupID: 7, TaskID: 11, Provenance: "campaign"}); !IsUnavailable(err) {
		t.Fatal("crypto failure not retryable", err)
	}
}

func TestU2UnknownExpiredAndMissingTokenStorage(t *testing.T) {
	s := fixture(t)
	link := issue(t, s)
	ctx := context.Background()
	for _, token := range []string{"", "bad-token", strings.Repeat("a", 43)} {
		if _, err := s.Lookup(ctx, token); !errors.Is(err, ErrUnknownToken) {
			t.Fatal("unknown token did not fall back", err)
		}
		if _, err := s.Consume(ctx, token, nil); !errors.Is(err, ErrUnknownToken) {
			t.Fatal("unknown consume did not fall back", err)
		}
	}
	exec(t, s.DB, `UPDATE okwhip_unsubscribe_tokens SET expires_at=?`, time.Now().Unix())
	if _, err := s.Lookup(ctx, link.Token); !errors.Is(err, ErrExpiredToken) {
		t.Fatal(err)
	}
	if _, err := s.Consume(ctx, link.Token, nil); !errors.Is(err, ErrExpiredToken) {
		t.Fatal(err)
	}
	if count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 {
		t.Fatal("fallback wrote suppression")
	}
	exec(t, s.DB, `DROP TABLE okwhip_unsubscribe_tokens`)
	if _, err := s.Lookup(ctx, link.Token); !IsUnavailable(err) {
		t.Fatal("missing storage claimed unknown/success", err)
	}
	if _, err := s.Consume(ctx, link.Token, nil); !IsUnavailable(err) {
		t.Fatal("consumer repaired missing storage", err)
	}
	if _, err := s.Issue(ctx, Reference{Recipient: "safe@example.invalid", GroupID: 7, TaskID: 11, Provenance: "campaign"}); !IsUnavailable(err) {
		t.Fatal("issuance storage failure permanent", err)
	}
}
