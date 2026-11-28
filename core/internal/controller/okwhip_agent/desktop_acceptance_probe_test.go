package okwhip_agent_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUMDesktopReadinessProbeUsesJSONWithoutCredential(t *testing.T) {
	checked := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 16))
		valid := err == nil && r.Method == "POST" && string(body) == "{}" &&
			r.Header.Get("Content-Type") == "application/json" &&
			r.Header.Get("Authorization") == "" && r.Header.Get("Cookie") == ""
		checked <- valid
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	desktopWaitProbe(t, context.Background(), "POST", server.URL, http.StatusUnauthorized)
	if !<-checked {
		t.Fatal("desktop readiness must reach JSON parsing without any credential")
	}
}
