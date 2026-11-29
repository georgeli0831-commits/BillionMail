package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/agenthttp"
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const desktopUIOrigin = "http://127.0.0.1:4360"

// Manual only: the caller owns the global PG fixture lease until this test
// returns. No application entrypoint, send controller, timer or SMTP is started.
func TestUMDesktopAcceptance(t *testing.T) {
	if os.Getenv("UM_DESKTOP_ACCEPTANCE") != "true" {
		t.Skip("manual desktop acceptance is opt-in")
	}
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Fatal("desktop acceptance requires the caller's shared PG fixture lease")
	}
	directory := os.Getenv("UM_ACCEPTANCE_ARTIFACT_DIR")
	if !filepath.IsAbs(directory) || os.MkdirAll(directory, 0700) != nil {
		t.Fatal("desktop acceptance requires an absolute writable artifact directory")
	}
	stopPath := filepath.Join(directory, "stop-desktop-acceptance")
	if _, err := os.Stat(stopPath); !os.IsNotExist(err) {
		t.Fatal("remove the prior desktop stop sentinel before starting")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal("desktop acceptance project root unavailable")
	}
	node := os.Getenv("UM_NODE_BINARY")
	if !filepath.IsAbs(node) {
		t.Fatal("set UM_NODE_BINARY to the verified absolute Node 24 executable")
	}
	version, err := exec.Command(node, "--version").Output()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(version)), "v24.") {
		t.Fatal("desktop acceptance requires Node 24")
	}
	for _, path := range []string{"mcp/dist/http-main.js", "mcp/dist/stdio-main.js", "core/frontend/dist-local-preview/index.html", "mcp/dev/acceptance-ui.py"} {
		if info, err := os.Stat(filepath.Join(root, path)); err != nil || !info.Mode().IsRegular() {
			t.Fatal("build the desktop acceptance assets before starting")
		}
	}
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithTimeout(signalCtx, 4*time.Hour)
	defer cancel()
	f := newDesktopOwnerFixture(t)
	t.Cleanup(func() { desktopPublicStatus(t, f, directory, "stopped") })
	manifest := desktopPrivateManifest(t, f)
	runtime, err := agenthttp.Start(ctx, f.db)
	if err != nil {
		t.Fatal("desktop Go agent listener failed")
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if runtime.Stop(stop) != nil {
			t.Error("desktop Go agent shutdown failed")
		}
	})
	baseEnv := []string{"PATH=" + os.Getenv("PATH")}
	nodeProcess := desktopStartChild(t, node, []string{filepath.Join(root, "mcp", "dist", "http-main.js")}, append(baseEnv,
		"BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN=http://127.0.0.1:18951", "BILLIONMAIL_OKWHIP_MCP_HTTP_PORT=18952"))
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("desktop Python runtime unavailable")
	}
	uiProcess := desktopStartChild(t, python, []string{filepath.Join(root, "mcp", "dev", "acceptance-ui.py")}, append(baseEnv,
		"PYTHONDONTWRITEBYTECODE=1", "UM_ACCEPTANCE_MANIFEST="+manifest))
	for _, probe := range []struct {
		method, url string
		status      int
	}{
		{"GET", desktopUIOrigin + "/outreach/mcp", 200},
		{"GET", "http://127.0.0.1:18951" + agenthttp.CatalogPath, 401},
		{"POST", "http://127.0.0.1:18952/api/okwhip/mcp", 401},
	} {
		desktopWaitProbe(t, ctx, probe.method, probe.url, probe.status)
	}
	for _, child := range []*desktopChild{nodeProcess, uiProcess} {
		select {
		case <-child.done:
			t.Fatal("desktop subprocess exited before readiness")
		default:
		}
	}
	desktopPublicStatus(t, f, directory, "ready")
	// No manifest path, session value, bearer, request or response is logged.
	t.Log("UM desktop acceptance ready: http://127.0.0.1:4360/outreach/mcp")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-nodeProcess.done:
			t.Fatal("desktop Node HTTP transport stopped before acceptance ended")
		case <-uiProcess.done:
			t.Fatal("desktop synthetic UI stopped before acceptance ended")
		case <-ticker.C:
			if info, err := os.Lstat(stopPath); err == nil && info.Mode().IsRegular() {
				return
			}
			desktopPublicStatus(t, f, directory, "ready")
		}
	}
}

type desktopChild struct {
	command *exec.Cmd
	done    chan struct{}
}

func desktopStartChild(t *testing.T, binary string, args, environment []string) *desktopChild {
	t.Helper()
	child := &desktopChild{command: exec.Command(binary, args...), done: make(chan struct{})}
	child.command.Env = environment
	child.command.Stdout, child.command.Stderr = io.Discard, io.Discard
	if child.command.Start() != nil {
		t.Fatal("desktop acceptance subprocess failed to start")
	}
	go func() { _ = child.command.Wait(); close(child.done) }()
	t.Cleanup(func() {
		_ = child.command.Process.Signal(syscall.SIGTERM)
		select {
		case <-child.done:
		case <-time.After(5 * time.Second):
			_ = child.command.Process.Kill()
			<-child.done
		}
	})
	return child
}

func desktopWaitProbe(t *testing.T, ctx context.Context, method, url string, status int) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	client := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		var body io.Reader
		if method == http.MethodPost {
			// Node parses JSON before asking Go to authenticate. A valid, fixed
			// body reaches the unauthenticated boundary without any credential.
			body = strings.NewReader("{}")
		}
		request, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			t.Fatal("desktop readiness probe unavailable")
		}
		if method == http.MethodPost {
			request.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(request)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
			_ = response.Body.Close()
			uiMarked := !strings.HasPrefix(url, desktopUIOrigin) || response.Header.Get("X-UM-Desktop-Acceptance") == "synthetic"
			if response.StatusCode == status && uiMarked {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("desktop acceptance canceled before readiness")
		case <-deadline.C:
			t.Fatal("desktop acceptance readiness failed")
		case <-ticker.C:
		}
	}
}
