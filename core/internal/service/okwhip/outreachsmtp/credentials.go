// Package outreachsmtp implements authenticated, provider-bound mail transports.
// It cannot dial directly. Audience, suppression, quota and durable attempt
// checks belong to the caller, before it admits a message to this transport.
package outreachsmtp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"regexp"
	"strings"
)

const (
	KeyEnv               = "BILLIONMAIL_OKWHIP_OUTREACH_KEY"
	credentialVersion    = "v1."
	aliCredentialVersion = "aliyun.v1."
	ProviderGmail        = "gmail"
	ProviderAliyun       = "aliyun"
)

var (
	ErrCredential      = errors.New("开发邮箱凭据或独立加密密钥不可用")
	appPasswordPattern = regexp.MustCompile(`^(?:[a-zA-Z0-9]{16}|[a-zA-Z0-9]{4}(?: [a-zA-Z0-9]{4}){3})$`)
	aliPasswordPattern = regexp.MustCompile(`^(?:[!-~]{16}|[!-~]{4}(?: [!-~]{4}){3})$`)
)

// The key is provisioned separately from the credential database, broker
// secret and other mail providers. No generated or legacy fallback is used.
func credentialCipher() (cipher.AEAD, error) {
	raw := os.Getenv(KeyEnv)
	if len(raw) != base64.StdEncoding.EncodedLen(32) {
		return nil, ErrCredential
	}
	key, err := base64.StdEncoding.Strict().DecodeString(raw)
	defer clear(key)
	if err != nil || len(key) != 32 || [32]byte(key) == [32]byte{} {
		return nil, ErrCredential
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrCredential
	}
	return cipher.NewGCM(block)
}

func KeyReady() bool {
	_, err := credentialCipher()
	return err == nil
}

type credentialFormat struct {
	provider, prefix, binding string
	pattern                   *regexp.Regexp
}

// Preserve both the original Workspace wire format and its authenticated
// label. Replacing only the clear prefix cannot redirect an existing secret.
var formats = [...]credentialFormat{
	{ProviderGmail, credentialVersion, "okwhip:workspace:app-password:v1\x00", appPasswordPattern},
	{ProviderAliyun, aliCredentialVersion, "okwhip:aliyun:app-password:v1\x00", aliPasswordPattern},
}

// ProviderOf reads the envelope type only. A caller must still authenticate
// the credential against the mailbox before making a connection.
func ProviderOf(sealed string) string {
	format, _ := parseCredential(sealed)
	return format.provider
}

func parseCredential(sealed string) (credentialFormat, []byte) {
	const size = 12 + 16 + 16 // GCM nonce, client password, tag
	for _, f := range formats {
		if raw, ok := strings.CutPrefix(sealed, f.prefix); ok && len(raw) == base64.RawURLEncoding.EncodedLen(size) {
			if b, err := base64.RawURLEncoding.Strict().DecodeString(raw); err == nil && len(b) == size {
				return f, b
			}
		}
	}
	return credentialFormat{}, nil
}

// Seal is retained for existing Workspace callers.
func Seal(email, appPassword string) (string, error) {
	return SealFor(ProviderGmail, email, appPassword)
}

// SealFor accepts a provider-issued client password. Only the returned
// authenticated ciphertext may be persisted.
func SealFor(provider, email, appPassword string) (string, error) {
	if !validSender(email) {
		return "", ErrIdentity
	}
	var format credentialFormat
	for _, f := range formats {
		if f.provider == provider {
			format = f
			break
		}
	}
	if format.pattern == nil || !format.pattern.MatchString(appPassword) {
		return "", ErrCredential
	}
	aead, err := credentialCipher()
	if err != nil {
		return "", ErrCredential
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", ErrCredential
	}
	plain := []byte(strings.ReplaceAll(appPassword, " ", ""))
	defer clear(plain)
	sealed := aead.Seal(nonce, nonce, plain, []byte(format.binding+email))
	return format.prefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// openCredential stays private to the transport. There is no plaintext read API.
func openCredential(email, credential string) ([]byte, error) {
	format, b := parseCredential(credential)
	if b == nil || !validSender(email) {
		return nil, ErrCredential
	}
	aead, err := credentialCipher()
	if err != nil {
		return nil, ErrCredential
	}
	if len(b) != aead.NonceSize()+16+aead.Overhead() {
		return nil, ErrCredential
	}
	n := aead.NonceSize()
	plain, err := aead.Open(nil, b[:n], b[n:], []byte(format.binding+email))
	if err != nil || len(plain) != 16 || !format.pattern.Match(plain) {
		clear(plain)
		return nil, ErrCredential
	}
	return plain, nil
}

// CheckCredential tests address binding and key availability without authenticating
// to a provider or returning any plaintext. It is not a delivery readiness signal.
func CheckCredential(email, credential string) error {
	plain, err := openCredential(email, credential)
	clear(plain)
	return err
}
