package rbac

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

// Read from the database on every validation: the options cache is process-local,
// so it cannot provide immediate revocation when another process rotates a token.
func loadCurrentAPIToken(ctx context.Context) (string, error) {
	value, err := g.DB().Model("bm_options").Ctx(ctx).Where("name", "API_TOKEN").Value("value")
	if err != nil || value == nil || value.IsEmpty() {
		return "", errors.New("API credential unavailable")
	}
	// OptionsMgr stores string values verbatim, not as JSON string literals.
	return value.String(), nil
}

func (s *JWTService) validateCurrentAPIToken(presented string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	load := s.apiTokenReader
	if load == nil {
		load = loadCurrentAPIToken
	}
	current, err := load(ctx)
	if err != nil || current == "" {
		return errors.New("invalid token")
	}
	actual := sha256.Sum256([]byte(strings.TrimPrefix(presented, "Bearer ")))
	expected := sha256.Sum256([]byte(current))
	if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
		return errors.New("invalid token")
	}
	return nil
}
