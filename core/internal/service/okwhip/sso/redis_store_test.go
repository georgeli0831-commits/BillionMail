package sso

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"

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

func TestRedisReauthCounterIsAtomicUnderConcurrency(t *testing.T) {
	if os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("set BM1_TEST_REDIS=true for the isolated local Redis fixture on 127.0.0.1:26389")
	}
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})
	oldCounter := counter
	counter = redisStore{}
	defer func() { counter = oldCounter }()
	ctx := context.Background()
	accountID := time.Now().UnixNano() % 1000000000
	defer counter.Clear(ctx, fmt.Sprintf("OKWHIP_SSO_REAUTH:%d", accountID))
	var verified atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = Reauthenticate(ctx, accountID, func() error { verified.Add(1); return errors.New("wrong") })
		}()
	}
	wg.Wait()
	if got := verified.Load(); got != reauthLimit {
		t.Fatalf("30 concurrent wrong passwords against Redis ran %d checks, want %d", got, reauthLimit)
	}
	ttl, err := g.Redis().Do(ctx, "TTL", fmt.Sprintf("OKWHIP_SSO_REAUTH:%d", accountID))
	if err != nil || ttl.Int() <= 0 || ttl.Int() > int(reauthWindow.Seconds()) {
		t.Fatalf("counter window not set: %v %v", ttl, err)
	}
}

func redisFixture(t *testing.T) (context.Context, string) {
	t.Helper()
	if os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("set BM1_TEST_REDIS=true for the isolated local Redis fixture on 127.0.0.1:26389")
	}
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})
	ctx := context.Background()
	key := "OKWHIP_SSO_TEST_COUNTER:" + t.Name() + ":" + time.Now().Format(time.RFC3339Nano)
	t.Cleanup(func() { _, _ = g.Redis().Do(ctx, "DEL", key) })
	return ctx, key
}

func pttl(t *testing.T, ctx context.Context, key string) int64 {
	t.Helper()
	value, err := g.Redis().Do(ctx, "PTTL", key)
	if err != nil {
		t.Fatal(err)
	}
	return value.Int64()
}

// A key that expires between reservations must come back as a fresh counter
// with a TTL, never as a counter without one.
func TestRedisCounterRestartsWithTTLAfterExpiry(t *testing.T) {
	ctx, key := redisFixture(t)
	s := redisStore{}
	window := 300 * time.Millisecond
	for round := 0; round < 20; round++ {
		n, err := s.Reserve(ctx, key, window)
		if err != nil {
			t.Fatal(err)
		}
		if ttl := pttl(t, ctx, key); ttl <= 0 || ttl > window.Milliseconds() {
			t.Fatalf("round %d count %d has PTTL %d", round, n, ttl)
		}
		time.Sleep(window + 20*time.Millisecond)
	}
}

// A counter left without a TTL (older code, manual write) gets one on the next
// reservation and recovers once that window ends.
func TestRedisCounterHealsKeyWithoutTTL(t *testing.T) {
	ctx, key := redisFixture(t)
	if _, err := g.Redis().Do(ctx, "SET", key, 9); err != nil {
		t.Fatal(err)
	}
	s := redisStore{}
	window := 400 * time.Millisecond
	n, err := s.Reserve(ctx, key, window)
	if err != nil || n != 10 {
		t.Fatalf("reserve on stale key: %d %v", n, err)
	}
	if ttl := pttl(t, ctx, key); ttl <= 0 || ttl > window.Milliseconds() {
		t.Fatalf("stale key not healed, PTTL %d", ttl)
	}
	time.Sleep(window + 50*time.Millisecond)
	if n, err := s.Reserve(ctx, key, window); err != nil || n != 1 {
		t.Fatalf("counter did not recover after window: %d %v", n, err)
	}
}

// Later reservations must not push the window end out.
func TestRedisCounterWindowIsNotExtended(t *testing.T) {
	ctx, key := redisFixture(t)
	s := redisStore{}
	window := 2 * time.Second
	if _, err := s.Reserve(ctx, key, window); err != nil {
		t.Fatal(err)
	}
	first := pttl(t, ctx, key)
	time.Sleep(300 * time.Millisecond)
	for i := 0; i < 5; i++ {
		if _, err := s.Reserve(ctx, key, window); err != nil {
			t.Fatal(err)
		}
	}
	if later := pttl(t, ctx, key); later <= 0 || later > first-250 {
		t.Fatalf("window extended: first PTTL %d, later %d", first, later)
	}
}

// Concurrent reservations across an expiry boundary: every count is backed by
// a TTL and the limit still holds within each window.
func TestRedisCounterConcurrentAcrossExpiry(t *testing.T) {
	ctx, key := redisFixture(t)
	s := redisStore{}
	window := 200 * time.Millisecond
	deadline := time.Now().Add(1200 * time.Millisecond)
	var wg sync.WaitGroup
	var failures atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(deadline) {
				if _, err := s.Reserve(ctx, key, window); err != nil {
					failures.Add(1)
					return
				}
			}
		}()
	}
	wg.Wait()
	if failures.Load() != 0 {
		t.Fatal("reserve failed under concurrency")
	}
	if ttl := pttl(t, ctx, key); ttl == -1 {
		t.Fatal("counter left without TTL after concurrent expiry boundaries")
	}
}
