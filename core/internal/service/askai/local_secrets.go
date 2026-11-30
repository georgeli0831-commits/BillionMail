package askai

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const AIMasterKeyFileEnv = "BILLIONMAIL_AI_MASTER_KEY_FILE"

var secretMu sync.Mutex
var errLocalSecret = errors.New("AI 密钥存储不可用，请检查私密主密钥文件与权限")

func privateRegularRead(path string, limit int64, private bool) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit || private && info.Mode().Perm() != 0600 {
		return nil, errLocalSecret
	}
	return io.ReadAll(io.LimitReader(file, limit+1))
}

func localMasterKey(create bool) ([]byte, error) {
	secretMu.Lock()
	defer secretMu.Unlock()
	path := os.Getenv(AIMasterKeyFileEnv)
	if path == "" {
		path = filepath.Join(SUPPLIER_CONFIG_PATH, ".ai-master-key")
	} else if !filepath.IsAbs(path) {
		return nil, errLocalSecret
	}
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, errLocalSecret
		}
	}
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0022 != 0 {
		return nil, errLocalSecret
	}
	key, err := privateRegularRead(path, 32, true)
	if os.IsNotExist(err) && !create {
		return nil, errLocalSecret
	}
	if os.IsNotExist(err) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, errLocalSecret
		}
		file, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
		if os.IsExist(createErr) {
			key, err = privateRegularRead(path, 32, true)
		} else if createErr != nil {
			return nil, errLocalSecret
		} else {
			err = file.Chmod(0600)
			if err == nil {
				_, err = file.Write(key)
			}
			if err == nil {
				err = file.Sync()
			}
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				return nil, errLocalSecret
			}
		}
	}
	if err != nil || len(key) != 32 {
		return nil, errLocalSecret
	}
	return key, nil
}

func localGCM(create bool) (cipher.AEAD, error) {
	key, err := localMasterKey(create)
	if err != nil {
		return nil, errLocalSecret
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errLocalSecret
	}
	return cipher.NewGCM(block)
}

// EncryptLocalSecret shares the local AES-GCM policy with approved settings
// stores. Plaintext and master-key bytes must never be returned by public APIs.
func EncryptLocalSecret(plaintext string) (string, error) {
	if plaintext == "" || len(plaintext) > 8192 || strings.ContainsAny(plaintext, "\r\n\x00") {
		return "", errors.New("AI API Key 格式无效")
	}
	gcm, err := localGCM(true)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", errLocalSecret
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte("billionmail-local-secret:v1"))
	return "enc:v1:" + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func DecryptLocalSecret(ciphertext string) (string, error) {
	if !strings.HasPrefix(ciphertext, "enc:v1:") || len(ciphertext) > 16384 {
		return "", errLocalSecret
	}
	gcm, err := localGCM(false)
	if err != nil {
		return "", err
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(ciphertext, "enc:v1:"))
	if err != nil || len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return "", errLocalSecret
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("billionmail-local-secret:v1"))
	if err != nil {
		return "", errLocalSecret
	}
	return string(plain), nil
}
