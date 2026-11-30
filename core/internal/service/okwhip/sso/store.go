package sso

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

// OneTime stores single-use values. Take must atomically read and delete.
type OneTime interface {
	Put(ctx context.Context, key, value string, ttl time.Duration) error
	Take(ctx context.Context, key string) (string, bool, error)
}

type redisStore struct{}

func (redisStore) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	_, err := g.Redis().Do(ctx, "SET", key, value, "EX", int64(ttl.Seconds()), "NX")
	return err
}

func (redisStore) Take(ctx context.Context, key string) (string, bool, error) {
	value, err := g.Redis().Do(ctx, "GETDEL", key)
	if err != nil {
		return "", false, err
	}
	if value.IsNil() || value.String() == "" {
		return "", false, nil
	}
	return value.String(), true, nil
}

// store is replaced by an in-memory implementation in tests.
var store OneTime = redisStore{}

type memoryStore struct {
	sync.Mutex
	values map[string]memoryValue
}
type memoryValue struct {
	value   string
	expires time.Time
}

func newMemoryStore() *memoryStore { return &memoryStore{values: map[string]memoryValue{}} }

func (m *memoryStore) Put(_ context.Context, key, value string, ttl time.Duration) error {
	m.Lock()
	defer m.Unlock()
	m.values[key] = memoryValue{value, now().Add(ttl)}
	return nil
}

func (m *memoryStore) Take(_ context.Context, key string) (string, bool, error) {
	m.Lock()
	defer m.Unlock()
	item, ok := m.values[key]
	delete(m.values, key)
	if !ok || now().After(item.expires) {
		return "", false, nil
	}
	return item.value, true, nil
}

func randomToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func sameDigest(raw, expected string) bool {
	if raw == "" || expected == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(digest(raw)), []byte(expected)) == 1
}

func putJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return store.Put(ctx, key, string(raw), ttl)
}

func takeJSON(ctx context.Context, key string, value any) error {
	raw, ok, err := store.Take(ctx, key)
	if err != nil || !ok {
		return ErrInvalid
	}
	if json.Unmarshal([]byte(raw), value) != nil {
		return ErrInvalid
	}
	return nil
}
