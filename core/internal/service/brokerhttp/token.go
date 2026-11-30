package brokerhttp

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var tokenFormat = regexp.MustCompile(`^[a-f0-9]{64}$`)

func privateToken(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrBroker
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 {
		return "", ErrBroker
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", ErrBroker
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(before, actual) || !actual.Mode().IsRegular() || actual.Mode().Perm() != 0600 {
		return "", ErrBroker
	}
	raw, err := io.ReadAll(io.LimitReader(f, 66))
	if err != nil {
		return "", ErrBroker
	}
	token := strings.TrimSpace(string(raw))
	if !tokenFormat.MatchString(token) {
		return "", ErrBroker
	}
	return token, nil
}
