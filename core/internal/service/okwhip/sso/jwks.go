package sso

import (
	"billionmail-core/internal/service/brokerhttp"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// newHTTPClient uses the structured broker's "auth" purpose in the local
// profile and the original direct client otherwise. Tests replace it.
var newHTTPClient = func() (*http.Client, error) { return brokerhttp.Client("auth", 10*time.Second) }

var now = time.Now

type keySet struct {
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

var jwksCache = struct {
	sync.Mutex
	sets map[string]keySet
}{sets: map[string]keySet{}}

func resetJWKSCache() {
	jwksCache.Lock()
	jwksCache.sets = map[string]keySet{}
	jwksCache.Unlock()
}

// publicKey returns the RSA key for kid. An unknown kid triggers at most one
// refetch per minute, so a forged kid cannot be used to hammer the provider.
func publicKey(ctx context.Context, jwksURL, kid string) (*rsa.PublicKey, error) {
	if kid == "" || len(kid) > 128 {
		return nil, ErrInvalid
	}
	jwksCache.Lock()
	set, ok := jwksCache.sets[jwksURL]
	jwksCache.Unlock()
	fresh := ok && now().Sub(set.fetched) < 10*time.Minute
	if key := set.keys[kid]; key != nil && fresh {
		return key, nil
	}
	if ok && now().Sub(set.fetched) < time.Minute {
		if key := set.keys[kid]; key != nil {
			return key, nil
		}
		return nil, ErrInvalid
	}
	keys, err := fetchJWKS(ctx, jwksURL)
	if err != nil {
		return nil, err
	}
	jwksCache.Lock()
	jwksCache.sets[jwksURL] = keySet{keys: keys, fetched: now()}
	jwksCache.Unlock()
	if key := keys[kid]; key != nil {
		return key, nil
	}
	return nil, ErrInvalid
}

func fetchJWKS(ctx context.Context, jwksURL string) (map[string]*rsa.PublicKey, error) {
	client, err := newHTTPClient()
	if err != nil {
		return nil, errors.New("登录服务连接不可用")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("登录服务连接失败")
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || media != "application/json" {
		return nil, errors.New("登录服务密钥读取失败")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10+1))
	if err != nil || len(raw) > 64<<10 {
		return nil, errors.New("登录服务密钥读取失败")
	}
	var doc struct {
		Keys []struct {
			Kty, Kid, Use, Alg, N, E string
		} `json:"keys"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Keys) == 0 || len(doc.Keys) > 20 {
		return nil, errors.New("登录服务密钥格式无效")
	}
	keys := map[string]*rsa.PublicKey{}
	for _, item := range doc.Keys {
		if item.Kty != "RSA" || item.Kid == "" || (item.Use != "" && item.Use != "sig") || (item.Alg != "" && item.Alg != "RS256") {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(item.N)
		e, errE := base64.RawURLEncoding.DecodeString(item.E)
		if errN != nil || errE != nil || len(n) < 256 || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := int(new(big.Int).SetBytes(e).Int64())
		if exponent < 3 || exponent%2 == 0 {
			continue
		}
		keys[item.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
	}
	if len(keys) == 0 {
		return nil, errors.New("登录服务密钥格式无效")
	}
	return keys, nil
}

// Claims are the subset of OIDC / Access claims this package relies on.
type Claims struct {
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"`
	Nonce         string `json:"nonce"`
	Type          string `json:"type"`
	jwt.RegisteredClaims
}

// verifyRS256 enforces RS256 with a JWKS key, required exp/iat, the exact
// audience and one of the allowed issuers. Everything else is rejected.
func verifyRS256(ctx context.Context, raw, jwksURL, audience string, issuers []string) (*Claims, error) {
	if raw == "" || len(raw) > 16<<10 {
		return nil, ErrInvalid
	}
	claims := &Claims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(60*time.Second),
		jwt.WithTimeFunc(now),
	)
	token, err := parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (interface{}, error) {
		kid, _ := token.Header["kid"].(string)
		return publicKey(ctx, jwksURL, kid)
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalid
	}
	if claims.IssuedAt == nil || claims.Subject == "" || len(claims.Subject) > 255 {
		return nil, ErrInvalid
	}
	for _, issuer := range issuers {
		if claims.Issuer == issuer {
			return claims, nil
		}
	}
	return nil, ErrInvalid
}
