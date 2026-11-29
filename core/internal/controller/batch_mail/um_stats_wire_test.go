package batch_mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestUMStatsControllerWirePostgres(t *testing.T) {
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL")
	}
	t.Setenv("UM_STATS_WIRE_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUMStatsControllerWireFixture$", "-test.v")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Logf("%s", output)
}

func TestUMStatsControllerWireFixture(t *testing.T) {
	if os.Getenv("UM_STATS_WIRE_FIXTURE") != "true" {
		t.Skip("subprocess only")
	}
	f := newUMStatsFixture(t)
	actual := map[string]string{}
	for _, empty := range []bool{false, true} {
		if empty {
			f.empty(t)
		}
		for _, mode := range []struct{ name, bm4, u1 string }{{"off", "false", "false"}, {"bm4", "true", "false"}, {"u1", "true", "true"}} {
			t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", mode.bm4)
			t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", mode.u1)
			for _, language := range []string{"en", "zh"} {
				for name, path := range umStatsPaths {
					key := mode.name + "/" + language + "/" + name
					if empty {
						key += "/empty"
					}
					actual[key] = string(f.request(t, path+"&lang="+language))
				}
			}
		}
	}
	path := filepath.Join("testdata", "um-stats-wire.json")
	if os.Getenv("UM_CAPTURE_ORIGINAL_STATS") == "true" {
		data, err := json.MarshalIndent(actual, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, append(data, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		t.Log("captured actual original-controller HTTP response bytes")
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]string
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if len(actual) != len(expected) {
		t.Fatalf("wire case count got=%d want=%d", len(actual), len(expected))
	}
	for key, want := range expected {
		if !bytes.Equal([]byte(actual[key]), []byte(want)) {
			t.Errorf("wire bytes changed %s\ngot  %s\nwant %s", key, actual[key], want)
		}
	}
}
