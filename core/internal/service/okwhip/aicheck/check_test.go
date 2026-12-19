package aicheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func args() []string {
	return []string{"okwhip-check-ai", "--synthetic-only", "--max-calls=5"}
}

func TestSyntheticCheckArgumentContract(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	c := checks{model: func() (string, error) { t.Fatal("invalid arguments reached the model loader"); return "", nil }}
	for _, bad := range [][]string{
		{command}, {command, "--synthetic-only"}, {command, "--max-calls=5"},
		{command, "--synthetic-only", "--max-calls=6"}, {command, "--max-calls=5", "--synthetic-only"},
		{"--synthetic-only", command, "--max-calls=5"}, append(args(), "--prompt=do-not-echo"), append(args(), args()...),
	} {
		var out bytes.Buffer
		handled, code := run(context.Background(), bad, &out, c)
		var got report
		if !handled || code != 2 || json.Unmarshal(out.Bytes(), &got) != nil || got != (report{Error: "INVALID_ARGUMENTS"}) || strings.Contains(out.String(), "do-not-echo") {
			t.Fatalf("bad command did not fail closed: %q", out.String())
		}
	}
	for _, normal := range [][]string{nil, {"server"}, {"--help"}} {
		var out bytes.Buffer
		if ok, _ := run(context.Background(), normal, &out, c); ok || out.Len() != 0 {
			t.Fatal("intercepted normal startup")
		}
	}
}

func TestSyntheticCheckOfflineNoConfiguration(t *testing.T) {
	// Isolate the real relative ../conf/supplier lookup as well as the broker.
	root := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "core")
	if err = os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(empty); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "")
	t.Setenv("BILLIONMAIL_AI_BROKER_TOKEN_FILE", "")
	for enabled, want := range map[string]string{"false": "BROKER_DISABLED", "true": "NOT_CONFIGURED"} {
		t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", enabled)
		var out bytes.Buffer
		handled, code := Run(args(), &out)
		var got report
		if !handled || code != 1 || json.Unmarshal(out.Bytes(), &got) != nil || got != (report{Error: want}) {
			t.Fatalf("wrong offline result %q", out.String())
		}
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatal("offline invocation created configuration")
	}
	files, err = os.ReadDir(empty)
	if err != nil || len(files) != 0 {
		t.Fatal("offline invocation created files")
	}
}

func TestSyntheticCheckFiveInOrderWithRedaction(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	for _, failure := range []string{"", "research", "amanda", "template", "translation", "audit"} {
		calls := []string{}
		check := func(name string) probe {
			return func(ctx context.Context, model string) bool {
				if _, ok := ctx.Deadline(); !ok || model != "hidden-model" {
					t.Fatal("unbounded or unexpected model")
				}
				calls = append(calls, name)
				return name != failure
			}
		}
		c := checks{
			model: func() (string, error) { return "hidden-model", nil },
			ready: func(model string) bool { return model == "hidden-model" },
			research: func(ctx context.Context, model string) (bool, string) {
				return check("research")(ctx, model), "hidden-provider-output"
			},
			amanda: check("amanda"), template: check("template"), translation: check("translation"), audit: check("audit"),
		}
		var out bytes.Buffer
		handled, code := run(context.Background(), args(), &out, c)
		if !handled || (code == 0) != (failure == "") || strings.Join(calls, ",") != "research,amanda,template,translation,audit" {
			t.Fatalf("unexpected order or retries: %v", calls)
		}
		var got report
		if json.Unmarshal(out.Bytes(), &got) != nil || got.OK != (failure == "") || got.Research != (failure != "research") ||
			got.Amanda != (failure != "amanda") || got.Template != (failure != "template") || got.Translation != (failure != "translation") ||
			got.Audit != (failure != "audit") || strings.Contains(out.String(), "hidden") ||
			(got.ResearchError == "CHECK_FAILED") != (failure == "research") {
			t.Fatalf("incorrect status or disclosure %q", out.String())
		}
	}
	if researchError("MODEL_OUTPUT_PARTIAL") != "MODEL_OUTPUT_PARTIAL" {
		t.Fatal("safe failure code lost")
	}
}

func TestSyntheticCheckFailuresNeverExposeErrors(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	for _, failure := range []string{"error", "panic", "not-ready", "cancelled"} {
		ctx, cancel := context.WithCancel(context.Background())
		if failure == "cancelled" {
			cancel()
		}
		c := checks{
			model: func() (string, error) {
				if failure == "error" {
					return "", errors.New("hidden-provider-error")
				}
				if failure == "panic" {
					panic("hidden-private-config")
				}
				return "hidden-model", nil
			},
			ready:    func(string) bool { return failure != "not-ready" },
			research: func(context.Context, string) (bool, string) { t.Fatal("failure triggered live call"); return false, "" },
		}
		var out bytes.Buffer
		handled, code := run(ctx, args(), &out, c)
		cancel()
		var got report
		if !handled || code != 1 || json.Unmarshal(out.Bytes(), &got) != nil || got.Error == "" || strings.Contains(out.String(), "hidden") {
			t.Fatalf("unsafe failure: %q", out.String())
		}
	}
}
