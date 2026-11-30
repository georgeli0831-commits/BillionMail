package askai

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var localChatID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func draftDirectory(chatID string, create bool) (string, error) {
	if !localChatID.MatchString(chatID) {
		return "", errors.New("AI 草稿标识无效")
	}
	dir := filepath.Join(CHAT_CONFIG_PATH, chatID)
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", errors.New("AI 草稿目录不可写")
		}
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return "", errors.New("AI 草稿目录不可用")
	}
	return dir, nil
}

func writeDraftFile(chatID, name string, raw []byte) error {
	dir, err := draftDirectory(chatID, false)
	if err != nil {
		return err
	}
	if err = writePrivateAIFile(filepath.Join(dir, name), raw); err != nil {
		return errors.New("AI 草稿保存失败")
	}
	return nil
}
