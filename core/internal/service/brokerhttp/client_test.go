package brokerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEnabledInvalidConfigurationNeverFallsBack(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "https://public.example.org")
	called := false
	_, err := Transport("ai", roundTripFunc(func(*http.Request) (*http.Response, error) { called = true; return nil, nil }))
	if !errors.Is(err, ErrBroker) || called {
		t.Fatal("enabled invalid broker did not fail before fallback")
	}
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	fallback := roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	next, err := Transport("ai", fallback)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("GET", "https://api.openai.com/v1/models", nil)
	next.RoundTrip(r)
	if !called {
		t.Fatal("nonlocal existing transport was not retained")
	}
}

func TestBrokerRelaysHeadersBeforeStreamingBody(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	var seen envelope
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://172.29.253.13:8088/v1/request" || r.Header.Get("Authorization") != "Bearer "+strings.Repeat("a", 64) {
			t.Fatal("wrong private broker request")
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader}, nil
	})
	transport := &transport{endpoint: "http://172.29.253.13:8088/v1/request", token: strings.Repeat("a", 64), purpose: "ai", next: next}
	request, _ := http.NewRequest("POST", "https://api.openai.com/v1/chat/completions", strings.NewReader(`{"stream":true}`))
	request.Header.Set("Authorization", "Bearer synthetic-provider-only")
	request.Header.Set("Cookie", "must-not-cross")
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	if seen.URL != request.URL.String() || seen.Headers["Authorization"] != "Bearer synthetic-provider-only" || seen.Headers["Cookie"] != "" {
		t.Fatal("upstream envelope or header isolation changed")
	}
	done := make(chan struct{})
	go func() { writer.Write([]byte("data: partial\n\n")); writer.Close(); close(done) }()
	raw, err := io.ReadAll(response.Body)
	if err != nil || string(raw) != "data: partial\n\n" {
		t.Fatal("stream body changed")
	}
	<-done
}

func TestCancelledAndNonHTTPSNeverReachBroker(t *testing.T) {
	called := false
	tr := &transport{next: roundTripFunc(func(*http.Request) (*http.Response, error) { called = true; return nil, nil })}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, _ := http.NewRequestWithContext(ctx, "POST", "https://api.openai.com/v1/chat/completions", nil)
	if _, err := tr.RoundTrip(r); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel not retained")
	}
	for _, raw := range []string{"http://api.openai.com/v1/models", "https://api.openai.com:587/v1/models", "https://user:secret@api.openai.com/v1/models"} {
		r, _ = http.NewRequest("GET", raw, nil)
		if _, err := tr.RoundTrip(r); !errors.Is(err, ErrBroker) {
			t.Fatal("unsafe target accepted")
		}
	}
	if called {
		t.Fatal("refused request reached broker")
	}
}

func TestPrivateTokenAndLocalOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := privateToken(path); err != nil {
		t.Fatal(err)
	}
	link := path + "-link"
	os.Symlink(path, link)
	if _, err := privateToken(link); err == nil {
		t.Fatal("token symlink accepted")
	}
	os.Chmod(path, 0644)
	if _, err := privateToken(path); err == nil {
		t.Fatal("wide token accepted")
	}
	t.Setenv("BILLIONMAIL_LOCAL_UI_PORT", "4361")
	if !LocalOrigin("127.0.0.1:4361", "http://127.0.0.1:4361") || LocalOrigin("127.0.0.1:4361", "https://evil.example.org") || LocalOrigin("evil.example.org:4361", "") {
		t.Fatal("local origin boundary changed")
	}
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", "http://172.29.253.13:8088")
	os.Chmod(path, 0600)
	t.Setenv("BILLIONMAIL_AI_BROKER_TOKEN_FILE", path)
	if _, err := Client("ai", time.Second); err != nil {
		t.Fatal(err)
	}
}
