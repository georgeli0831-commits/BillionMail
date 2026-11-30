package askai

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAIGenerateTestDisabledBeforeConfigOrNetwork(t *testing.T) {
	localAIFixture(t)
	for _, flag := range []string{"", "false", "TRUE", "malformed"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", flag)
			master := filepath.Join(t.TempDir(), "absent", "master")
			t.Setenv(AIMasterKeyFileEnv, master)
			calls := 0
			stubAIClient(t, func(*http.Request) (*http.Response, error) {
				calls++
				t.Fatal("disabled generate_test reached HTTP client")
				return nil, nil
			})
			result, err := GenerateTest(context.Background(), "../invalid-not-read", "", "")
			if result != nil || err == nil || !strings.Contains(err.Error(), "仅在本地") || calls != 0 {
				t.Fatalf("local-only gate must precede config/model validation: result=%v error=%v calls=%d", result, err, calls)
			}
			if _, err := os.Stat(filepath.Dir(master)); !os.IsNotExist(err) {
				t.Fatal("disabled generate_test created secret state")
			}
		})
	}
}
