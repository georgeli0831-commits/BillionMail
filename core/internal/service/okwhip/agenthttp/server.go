package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

const CatalogPath = "/api/okwhip/agent/v1/catalog"
const CallPath = "/api/okwhip/agent/v1/call"

type Runtime struct {
	server *http.Server
	cancel context.CancelFunc
	done   chan struct{}
}

func Start(ctx context.Context, db gdb.DB) (*Runtime, error) {
	if !agent.Enabled() {
		return &Runtime{}, nil
	}
	if err := agent.ValidateConfig(); err != nil {
		return nil, err
	}
	// Production never opens a TCP listener: only the remote read-only Unix
	// socket reached by the SSH forced-command relay.
	if os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") != "" {
		if !agent.RemoteEnabled() {
			return nil, errors.New("production MCP requires " + agent.RemoteModeEnv + "=" + agent.RemoteMode)
		}
		listener, err := listenSocket(socketPath)
		if err != nil {
			return nil, err
		}
		return serve(ctx, listener, SocketHandler(db)), nil
	}
	if agent.RemoteEnabled() {
		return nil, errors.New(agent.RemoteModeEnv + " is only valid in the production profile")
	}
	address, err := AddressFromEnv()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, err
	}
	runtime := serve(ctx, listener, Handler(db, listener.Addr().String()))
	return runtime, nil
}

func serve(ctx context.Context, listener net.Listener, handler http.Handler) *Runtime {
	child, cancel := context.WithCancel(ctx)
	runtime := &Runtime{cancel: cancel, done: make(chan struct{})}
	runtime.server = &http.Server{Handler: handler, BaseContext: func(net.Listener) context.Context { return child }, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(safeDiagnostic{}, "", 0)}
	go func() {
		defer close(runtime.done)
		defer cancel()
		if err := runtime.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			g.Log().Error(context.Background(), "MCP agent listener stopped unexpectedly")
		}
	}()
	go func() {
		<-child.Done()
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if runtime.server.Shutdown(stop) != nil {
			_ = runtime.server.Close()
		}
	}()
	return runtime
}

func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil || r.server == nil {
		return nil
	}
	r.cancel()
	if err := r.server.Shutdown(ctx); err != nil {
		_ = r.server.Close()
		return err
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func Handler(db gdb.DB, address string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveAgent(w, r, db, func(r *http.Request) error {
			peer, _, err := net.SplitHostPort(r.RemoteAddr)
			origins := r.Header.Values("Origin")
			if err != nil || peer != "127.0.0.1" || r.Host != address || len(origins) > 1 || (len(origins) == 1 && origins[0] != "http://"+address) {
				return agent.ErrForbidden
			}
			return nil
		}, nil)
	})
}

// serveAgent is the one request path of both the loopback listener and the
// remote read-only gate. admit runs before any token lookup; accept, when set,
// runs after the token is verified and before the catalog or any tool call.
func serveAgent(w http.ResponseWriter, r *http.Request, db gdb.DB, admit func(*http.Request) error, accept func(context.Context, agent.Identity) error) {
	{
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !agent.Enabled() {
			fail(w, agent.ErrDisabled)
			return
		}
		if err := admit(r); err != nil {
			fail(w, err)
			return
		}
		if r.URL.RawQuery != "" || r.URL.RawPath != "" {
			fail(w, agent.ErrInvalid)
			return
		}
		if (r.URL.Path != CatalogPath || r.Method != "GET") && (r.URL.Path != CallPath || r.Method != "POST") {
			fail(w, agent.ErrDisabled)
			return
		}
		values := r.Header.Values("Authorization")
		if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || len(values[0]) > 256 {
			fail(w, agent.ErrUnauthorized)
			return
		}
		store := agent.NewStore(db)
		identity, err := store.Authenticate(r.Context(), strings.TrimPrefix(values[0], "Bearer "))
		if err != nil {
			fail(w, err)
			return
		}
		if accept != nil {
			if err := accept(r.Context(), identity); err != nil {
				fail(w, err)
				return
			}
		}
		if r.URL.Path == CatalogPath {
			tools := []Tool{}
			for _, tool := range Tools() {
				if authz.Authorize(r.Context(), db, identity.Principal, authz.Action(tool.Name)) == nil {
					tools = append(tools, tool)
				}
			}
			write(w, http.StatusOK, map[string]interface{}{"tools": tools})
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			fail(w, agent.ErrInvalid)
			return
		}
		var request struct {
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		// The envelope adds a small fixed overhead to the shared 4MiB canonical
		// row limit. Each tool still enforces its own smaller argument contract.
		r.Body = http.MaxBytesReader(w, r.Body, 4*1024*1024+4096)
		raw, err := io.ReadAll(r.Body)
		if err != nil || strictjson.Decode(raw, &request) != nil {
			fail(w, agent.ErrInvalid)
			return
		}
		result, err := execute(r.Context(), db, identity, request.Tool, request.Arguments)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, http.StatusOK, map[string]interface{}{"result": result})
	}
}

type safeDiagnostic struct{}

func (safeDiagnostic) Write(raw []byte) (int, error) {
	g.Log().Warning(context.Background(), "MCP agent HTTP processing error; request details omitted")
	return len(raw), nil
}

func fail(w http.ResponseWriter, err error) {
	status := agent.HTTPStatus(err)
	if code(err) == "INVALID_ARGUMENT" {
		status = http.StatusBadRequest
	}
	if code(err) == "CONFLICT" || code(err) == "CONTACT_BLOCKED" {
		status = http.StatusConflict
	}
	if code(err) == "FORBIDDEN" {
		status = http.StatusForbidden
	}
	write(w, status, map[string]interface{}{"error": map[string]string{"code": code(err), "message": "Request could not be completed"}})
}
func write(w http.ResponseWriter, status int, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
