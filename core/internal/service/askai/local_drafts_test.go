package askai

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalAIDraftPersistenceRejectsFailedAndSymlinkWrites(t *testing.T) {
	root := localAIFixture(t)
	if err := SaveTempChat("synthetic-chat", &TempChat{ChatId: "synthetic-chat"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(CHAT_CONFIG_PATH, "synthetic-chat", "config.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("draft metadata must be privately persisted")
	}
	if err := SaveTempChat("../escape", &TempChat{}); err == nil {
		t.Fatal("unsafe draft id accepted")
	}
	target := filepath.Join(root, "unchanged-target")
	if err := os.WriteFile(target, []byte("synthetic unchanged"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(CHAT_CONFIG_PATH, "synthetic-chat", "code.html")); err != nil {
		t.Fatal(err)
	}
	if err := ModifyHtml("synthetic-chat", "must not write"); err == nil {
		t.Fatal("symlink HTML write reported success")
	}
	data, _ := os.ReadFile(target)
	if string(data) != "synthetic unchanged" {
		t.Fatal("symlink target was modified")
	}
}
