package rbac

import (
	"context"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/nosql/redis/v2"
	"github.com/gogf/gf/v2/database/gredis"
)

func redisFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("set BM1_TEST_REDIS=true for the isolated local Redis fixture on 127.0.0.1:26389")
	}
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})
}

// Okwhip modification, 2026-11-30: a refresh token is accepted only by the
// refresh endpoint; access and the currently configured API token keep working.
func TestTokenSubjectsAreSeparated(t *testing.T) {
	redisFixture(t)
	s := &JWTService{Secret: "synthetic-test-secret", AccessExpiry: time.Hour, RefreshExpiry: 24 * time.Hour}
	access, _, err := s.GenerateToken(7, "owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := s.GenerateRefreshToken(7, "owner")
	if err != nil {
		t.Fatal(err)
	}
	api, _, err := s.GenerateApiToken(7, "owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	s.apiTokenReader = func(context.Context) (string, error) { return api, nil }
	if c, err := s.ParseAccessToken(access); err != nil || c.AccountId != 7 {
		t.Fatal("access token rejected", err)
	}
	if c, err := s.ParseAccessToken("Bearer " + api); err != nil || !c.ApiToken {
		t.Fatal("existing API token rejected", err)
	}
	if _, err := s.ParseAccessToken(refresh); err == nil {
		t.Fatal("refresh token accepted as a business API credential")
	}
	if c, err := s.ParseRefreshToken(refresh); err != nil || c.AccountId != 7 {
		t.Fatal("refresh endpoint can no longer exchange a refresh token", err)
	}
	if _, err := s.ParseRefreshToken(access); err == nil {
		t.Fatal("access token accepted by the refresh endpoint")
	}
	if _, err := s.ParseRefreshToken(api); err == nil {
		t.Fatal("API token accepted by the refresh endpoint")
	}
	other := &JWTService{Secret: "other-secret", AccessExpiry: time.Hour}
	if _, err := other.ParseAccessToken(access); err == nil {
		t.Fatal("token signed with another secret accepted")
	}
}
