package sso

import (
	"context"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/nosql/redis/v2"
	"github.com/gogf/gf/v2/database/gredis"
)

func TestRedisOneTimeValuesAreAtomicSingleUse(t *testing.T) {
	if os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("set BM1_TEST_REDIS=true for the isolated local Redis fixture on 127.0.0.1:26389")
	}
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})
	ctx := context.Background()
	key := "OKWHIP_SSO_TEST:" + time.Now().Format(time.RFC3339Nano)
	s := redisStore{}
	if err := s.Put(ctx, key, "one", 2*time.Second); err != nil {
		t.Fatal(err)
	}
	_ = s.Put(ctx, key, "overwrite", 2*time.Second) // NX: must not replace
	if value, ok, err := s.Take(ctx, key); err != nil || !ok || value != "one" {
		t.Fatalf("take: %q %v %v", value, ok, err)
	}
	if _, ok, err := s.Take(ctx, key); err != nil || ok {
		t.Fatalf("value taken twice: %v %v", ok, err)
	}
	_ = s.Put(ctx, key, "short", time.Second)
	time.Sleep(1500 * time.Millisecond)
	if _, ok, _ := s.Take(ctx, key); ok {
		t.Fatal("expired value taken")
	}
}
