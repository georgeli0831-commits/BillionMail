package sso

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

// Counter is an atomic per-key counter with a fixed window.
type Counter interface {
	// Reserve atomically adds one and returns the new count. The window
	// starts at the first reservation and is not extended by later ones.
	Reserve(ctx context.Context, key string, window time.Duration) (int64, error)
	Clear(ctx context.Context, key string) error
}

// reserveScript increments and sets the window in one atomic step. The expiry
// is set only on the first increment, or when the key has no TTL (a counter
// left by older code or a manual write), so later attempts never extend the
// fixed window and a stuck counter heals itself within one window.
const reserveScript = `local n = redis.call('INCR', KEYS[1])
if n == 1 or redis.call('PTTL', KEYS[1]) < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return n`

func (redisStore) Reserve(ctx context.Context, key string, window time.Duration) (int64, error) {
	ms := window.Milliseconds()
	if ms <= 0 {
		return 0, errors.New("invalid counter window")
	}
	value, err := g.Redis().Do(ctx, "EVAL", reserveScript, 1, key, ms)
	if err != nil {
		return 0, err
	}
	return value.Int64(), nil
}

func (redisStore) Clear(ctx context.Context, key string) error {
	_, err := g.Redis().Do(ctx, "DEL", key)
	return err
}

var counter Counter = redisStore{}

func (m *memoryStore) Reserve(_ context.Context, key string, window time.Duration) (int64, error) {
	m.Lock()
	defer m.Unlock()
	item, ok := m.values[key]
	count := int64(0)
	if ok && now().Before(item.expires) {
		fmt.Sscan(item.value, &count)
	} else {
		item.expires = now().Add(window)
	}
	count++
	m.values[key] = memoryValue{fmt.Sprint(count), item.expires}
	return count, nil
}

func (m *memoryStore) Clear(_ context.Context, key string) error {
	m.Lock()
	defer m.Unlock()
	delete(m.values, key)
	return nil
}

// ErrTooManyAttempts is returned once the window's attempts are used up.
var ErrTooManyAttempts = errors.New("当前密码错误次数过多，请 5 分钟后再试")

const reauthLimit, reauthWindow = 5, 5 * time.Minute

// Reauthenticate pre-reserves one attempt atomically before running verify,
// so concurrent wrong passwords cannot exceed five per account per window. A
// correct password clears the counter.
func Reauthenticate(ctx context.Context, accountID int64, verify func() error) error {
	if accountID <= 0 {
		return ErrInvalid
	}
	key := fmt.Sprintf("OKWHIP_SSO_REAUTH:%d", accountID)
	count, err := counter.Reserve(ctx, key, reauthWindow)
	if err != nil {
		return errors.New("暂时无法校验当前密码，请稍后再试")
	}
	if count > reauthLimit {
		return ErrTooManyAttempts
	}
	if err = verify(); err != nil {
		return errors.New("当前密码不正确")
	}
	_ = counter.Clear(ctx, key)
	return nil
}
