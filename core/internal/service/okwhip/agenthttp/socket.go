package agenthttp

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"syscall"

	"billionmail-core/internal/service/okwhip/agent"

	"github.com/gogf/gf/v2/database/gdb"
)

// Okwhip modification, 2026-12-01: remote read-only MCP over SSH.
//
// In the production profile the agent API listens only on a Unix socket in a
// host directory mounted into core. The directory is root-owned, setgid and
// readable by the okwhip-mcp group (2750): the SSH user can connect to the
// socket (0660) but cannot create, remove or replace anything in it. The SSH
// forced-command relay builds every request itself and states the client
// fixed by the authorized key line. Each request must name
// a remote client, carry a token of that same client holding only read-only
// scopes and issued for at most seven days.

const (
	SocketDir    = "/run/okwhip-mcp"
	SocketHost   = "okwhip-mcp"
	RemoteHeader = "X-Okwhip-Remote-Client"
)

// socketPath is replaced only by tests.
var socketPath = SocketDir + "/agent.sock"

var errSocket = errors.New("remote MCP socket directory must be a root-owned setgid 2750 directory with a non-root group")

func ownership(info fs.FileInfo) (uid, gid uint32, ok bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return stat.Uid, stat.Gid, true
}

// listenSocket refuses symlinks, foreign owners and loose modes, removes only
// a stale socket it owns, and verifies the created socket is 0660 with the
// directory's group (inherited through setgid, no CAP_CHOWN needed).
func listenSocket(path string) (net.Listener, error) {
	dirPath := path[:len(path)-len("/agent.sock")]
	if dirPath+"/agent.sock" != path {
		return nil, errSocket
	}
	dir, err := os.Lstat(dirPath)
	if err != nil || !dir.IsDir() || dir.Mode()&fs.ModeSymlink != 0 || dir.Mode()&(fs.ModePerm|fs.ModeSetgid|fs.ModeSetuid|fs.ModeSticky) != fs.ModeSetgid|0o750 {
		return nil, errSocket
	}
	uid, gid, ok := ownership(dir)
	if !ok || uid != uint32(os.Geteuid()) || gid == 0 {
		return nil, errSocket
	}
	if old, err := os.Lstat(path); err == nil {
		oldUID, _, ok := ownership(old)
		if old.Mode().Type() != fs.ModeSocket || !ok || oldUID != uid {
			return nil, errors.New("remote MCP socket path is occupied by a foreign object")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	refuse := func(err error) (net.Listener, error) { _ = listener.Close(); return nil, err }
	if err := os.Chmod(path, 0o660); err != nil {
		return refuse(err)
	}
	created, err := os.Lstat(path)
	if err != nil {
		return refuse(err)
	}
	cUID, cGID, ok := ownership(created)
	if created.Mode().Type() != fs.ModeSocket || created.Mode().Perm() != 0o660 || !ok || cUID != uid || cGID != gid {
		return refuse(errors.New("remote MCP socket did not inherit the directory group with mode 0660"))
	}
	return listener, nil
}

// SocketHandler serves the relay. Admission happens before any token lookup;
// the profile check runs after the token is verified and before any catalog
// or tool work.
func SocketHandler(db gdb.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var client string
		serveAgent(w, r, db, func(r *http.Request) error {
			clients := r.Header.Values(RemoteHeader)
			if r.Host != SocketHost || len(r.Header.Values("Origin")) != 0 || len(clients) != 1 || !agent.IsRemoteClient(clients[0]) {
				return agent.ErrForbidden
			}
			client = clients[0]
			return nil
		}, func(_ context.Context, identity agent.Identity) error {
			if identity.ClientID != client || !agent.RemoteTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt) {
				return agent.ErrUnauthorized
			}
			return nil
		})
	})
}
