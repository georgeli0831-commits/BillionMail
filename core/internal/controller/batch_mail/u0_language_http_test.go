package batch_mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestU0APIKeyResponseBytesWithRealLanguagePacks(t *testing.T) {
	if os.Getenv("U0_TEST_POSTGRES") != "true" {
		t.Skip("set U0_TEST_POSTGRES=true for real-language-pack HTTP queue fixture")
	}
	t.Setenv("U0_SEND_LANGUAGE_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestU0APIKeyLanguageFixture$", "-test.v", "-test.timeout=25s")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("real language fixture: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func TestU0APIKeyLanguageFixture(t *testing.T) {
	if os.Getenv("U0_SEND_LANGUAGE_FIXTURE") != "true" {
		t.Skip("subprocess-only default ORM fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	f := u0RealLanguageFixture(t)
	// These v4.9 response bytes are also pinned by the existing legacy send suite.
	invalid := []byte(`{"success":false,"code":1001,"msg":"API key is invalid","data":null}`)
	baselineOnly := os.Getenv("U0_COMPARE_V49_API_BYTES") == "true"
	acceptHeaders := []string{"", "zh-CN,zh;q=0.9", "en-US,en;q=0.9"}
	if baselineOnly {
		acceptHeaders = []string{""}
	}
	for _, accept := range acceptHeaders {
		for _, path := range []string{"/api/batch_mail/api/send", "/api/batch_mail/api/batch_send"} {
			got := f.request(t, "POST", path, "wrong-synthetic-key", accept, map[string]interface{}{})
			if !bytes.Equal(got, invalid) {
				t.Errorf("API-key fallback error bytes changed for %s Accept-Language=%q: got=%s want=%s", path, accept, got, invalid)
			}
		}
	}
	for _, test := range []struct {
		path string
		body interface{}
		want string
	}{
		{"/api/batch_mail/api/send", map[string]string{"recipient": "single@example.invalid"}, `{"success":true,"code":0,"msg":"Email sent successfully","data":null}`},
		{"/api/batch_mail/api/batch_send", map[string]interface{}{"recipients": []string{"batch@example.invalid"}}, `{"success":true,"code":0,"msg":"Batch email send request accepted, 1 emails queued","data":null}`},
	} {
		got := f.request(t, "POST", test.path, "synthetic-u0-language-key", "", test.body)
		if string(got) != test.want {
			t.Errorf("v4.9 API-key success bytes changed: got=%s want=%s", got, test.want)
		}
	}
	queued, err := f.db.GetCount(context.Background(), `SELECT COUNT(*) FROM api_mail_logs WHERE status=0 AND send_time=0`)
	if err != nil || queued != 2 {
		t.Fatalf("expected two queued-only requests: count=%d error=%v", queued, err)
	}
	if baselineOnly {
		if !t.Failed() {
			t.Log("v4.9 no-language single/batch invalid-key and queued-success response bytes verified with real packs")
		}
		return
	}
	console := f.request(t, http.MethodGet, "/api/settings/get_version", "", "en-US", nil)
	var body struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(console, &body) != nil || body.Msg != "成功" {
		t.Errorf("fresh console did not stay Chinese with real pack: %s", console)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "true")
	for _, suffix := range []string{"", "?lang=zh"} {
		got := f.request(t, http.MethodPost, "/api/okwhip/v1/send_many"+suffix, "wrong-synthetic-key", "zh-CN", map[string]interface{}{"items": []map[string]string{{"recipient": "many@example.invalid", "external_id": "synthetic-language-one"}}})
		want := "API key is invalid"
		if suffix != "" {
			want = "API密钥无效"
		}
		var result struct {
			Data []struct {
				Error string `json:"error"`
			} `json:"data"`
		}
		if json.Unmarshal(got, &result) != nil || len(result.Data) != 1 || result.Data[0].Error != want {
			t.Errorf("BM1 per-item language changed for %q: %s", suffix, got)
		}
	}
	rows, err := f.db.GetCount(context.Background(), `SELECT COUNT(*) FROM bm_options`)
	if err != nil || rows != 0 {
		t.Fatalf("Accept-Language persisted a global preference: count=%d error=%v", rows, err)
	}
	if !t.Failed() {
		t.Logf("v4.9 legacy error/success bytes, BM1 item language and Chinese console verified with real packs; queued=%d", queued)
	}
}
