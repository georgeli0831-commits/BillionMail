// Package outreachsmtp implements one authenticated Workspace transport.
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
	KeyEnv            = "BILLIONMAIL_OKWHIP_OUTREACH_KEY"
	credentialVersion = "v1."
)

var (
	ErrCredential      = errors.New("开发邮箱凭据或独立加密密钥不可用")
	appPasswordPattern = regexp.MustCompile(`^(?:[a-zA-Z0-9]{16}|[a-zA-Z0-9]{4}(?: [a-zA-Z0-9]{4}){3})$`)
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

func associatedData(email string) []byte {
	return []byte("okwhip:workspace:app-password:v1\x00" + email)
}

// Seal accepts a Workspace app password, including the grouped display
// format. Only the returned authenticated ciphertext may be persisted.
func Seal(email, appPassword string) (string, error) {
	if !validSender(email) {
		return "", ErrIdentity
	}
	if !appPasswordPattern.MatchString(appPassword) {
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
	sealed := aead.Seal(nonce, nonce, plain, associatedData(email))
	return credentialVersion + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// openCredential stays private to the transport. There is no plaintext read API.
func openCredential(email, credential string) ([]byte, error) {
	payload, ok := strings.CutPrefix(credential, credentialVersion)
	if !ok || !validSender(email) {
		return nil, ErrCredential
	}
	aead, err := credentialCipher()
	if err != nil {
		return nil, ErrCredential
	}
	size := aead.NonceSize() + 16 + aead.Overhead()
	if len(payload) != base64.RawURLEncoding.EncodedLen(size) {
		return nil, ErrCredential
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(payload)
	if err != nil || len(b) != size {
		return nil, ErrCredential
	}
	n := aead.NonceSize()
	plain, err := aead.Open(nil, b[:n], b[n:], associatedData(email))
	if err != nil || len(plain) != 16 || !appPasswordPattern.Match(plain) {
		clear(plain)
		return nil, ErrCredential
	}
	return plain, nil
}

// CheckCredential tests address binding and key availability without authenticating
// to Google or returning any plaintext. It is not a delivery readiness signal.
func CheckCredential(email, credential string) error {
	plain, err := openCredential(email, credential)
	clear(plain)
	return err
}
