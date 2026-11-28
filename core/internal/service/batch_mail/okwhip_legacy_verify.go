package batch_mail

import (
	"context"
	"errors"
	"regexp"

	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/frame/g"
)

var legacyUnsubscribePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

// VerifyExistingUnsubscribeJWT preserves legacy validation while never creating
// or changing a signing key. It is safe for public GET requests and old links.
func VerifyExistingUnsubscribeJWT(ctx context.Context, raw string) (*UnsubscribeClaims, error) {
	if len(raw) > 4096 || !legacyUnsubscribePattern.MatchString(raw) {
		return nil, errors.New("invalid unsubscribe token")
	}
	value, err := g.DB().Model("bm_options").Ctx(ctx).Where("name", JWT_SECRET_KEY).Value("value")
	if err != nil {
		return nil, &unsubscribe.UnavailableError{Err: err}
	}
	if value == nil || value.String() == "" {
		return nil, errors.New("unsubscribe verification unavailable")
	}
	return parseUnsubscribeJWTWithSecret(raw, value.String())
}
