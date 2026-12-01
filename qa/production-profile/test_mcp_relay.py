"""Offline tests of the SSH forced-command MCP relay (contract v1).

A fake agent server on a temporary Unix socket records exactly what the relay
sends. The real Go socket gate is exercised end to end by
core/internal/service/okwhip/agenthttp/socket_test.go (TestRelayEndToEnd).
Okwhip modification, 2026-12-01.
"""
import http.server
import importlib.machinery
import importlib.util
import io
import json
import os
import socketserver
import tempfile
import threading
import unittest
from pathlib import Path

RELAY = Path(__file__).resolve().parents[2] / "deploy" / "production" / "mcp" / "okwhip-mcp-relay"
loader = importlib.machinery.SourceFileLoader("okwhip_mcp_relay", str(RELAY))
spec = importlib.util.spec_from_loader("okwhip_mcp_relay", loader)
relay = importlib.util.module_from_spec(spec)
loader.exec_module(relay)

TOKEN = "Bearer bmcp_" + "A" * 43
ENV = {"SSH_ORIGINAL_COMMAND": "okwhip-mcp-v1"}


class Server(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True


def handler_for(state):
    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def handle_one(self, method):
            length = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(length) if length else b""
            state["requests"].append({"method": method, "path": self.path, "headers": dict(self.headers.items()), "body": body,
                                      "header_names": [k.lower() for k in self.headers.keys()]})
            status, payload = state["reply"]
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

        def do_GET(self):
            self.handle_one("GET")

        def do_POST(self):
            self.handle_one("POST")

        # BaseHTTPRequestHandler requires a client address tuple; Unix sockets give ''.
        def address_string(self):
            return "unix"
    return Handler


class RelayTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.path = os.path.join(self.tmp.name, "agent.sock")
        self.state = {"requests": [], "reply": (200, b'{"tools":[]}\n')}
        self.server = Server(self.path, handler_for(self.state))
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.tmp.cleanup()

    def run_relay(self, data, argv=("relay", "claude-remote"), env=ENV, path=None):
        raw = data if isinstance(data, bytes) else json.dumps(data).encode()
        out, err = io.BytesIO(), io.BytesIO()
        code = relay.main(list(argv), dict(env), io.BytesIO(raw), out, err, path or self.path)
        return code, out.getvalue(), err.getvalue()

    def test_catalog(self):
        code, out, err = self.run_relay({"version": 1, "operation": "catalog", "authorization": TOKEN})
        self.assertEqual((code, err), (0, b""))
        self.assertEqual(json.loads(out), {"version": 1, "status": 200, "body": {"tools": []}})
        sent = self.state["requests"][0]
        self.assertEqual((sent["method"], sent["path"], sent["body"]), ("GET", "/api/okwhip/agent/v1/catalog", b""))
        self.assertEqual(sent["headers"]["Host"], "okwhip-mcp")
        self.assertEqual(sent["headers"]["X-Okwhip-Remote-Client"], "claude-remote")
        self.assertEqual(sent["headers"]["Authorization"], TOKEN)
        self.assertNotIn("content-type", sent["header_names"])
        self.assertLessEqual(set(sent["header_names"]), {"host", "authorization", "accept", "accept-encoding", "x-okwhip-remote-client", "connection"})

    def test_call_and_status_passthrough(self):
        self.state["reply"] = (403, b'{"error":{"code":"FORBIDDEN","message":"Request could not be completed"}}\n')
        code, out, _ = self.run_relay({"version": 1, "operation": "call", "authorization": TOKEN, "tool": "suppression_add",
                                       "arguments": {"kind": "email", "value": "a@example.org"}}, argv=("relay", "codex-remote"))
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out)["status"], 403)
        sent = self.state["requests"][0]
        self.assertEqual((sent["method"], sent["path"]), ("POST", "/api/okwhip/agent/v1/call"))
        self.assertEqual(sent["headers"]["Content-Type"], "application/json")
        self.assertEqual(sent["headers"]["X-Okwhip-Remote-Client"], "codex-remote")
        self.assertEqual(json.loads(sent["body"]), {"tool": "suppression_add", "arguments": {"kind": "email", "value": "a@example.org"}})

    def assert_refused(self, data, **kwargs):
        code, out, err = self.run_relay(data, **kwargs)
        self.assertEqual((code, out), (64, b""))
        self.assertEqual(err, b"okwhip MCP relay: request refused.\n")
        self.assertEqual(self.state["requests"], [])

    def test_identity_and_marker(self):
        good = {"version": 1, "operation": "catalog", "authorization": TOKEN}
        for argv in (("relay",), ("relay", "codex-desktop"), ("relay", "claude-remote", "extra")):
            self.assert_refused(good, argv=argv)
        for env in ({}, {"SSH_ORIGINAL_COMMAND": "okwhip-mcp-v1 "}, {"SSH_ORIGINAL_COMMAND": "sh -c id"}, {"SSH_ORIGINAL_COMMAND": "okwhip-mcp-v2"}):
            self.assert_refused(good, env=env)

    def test_envelope_refusals(self):
        call = {"version": 1, "operation": "call", "authorization": TOKEN, "tool": "get_task_overview", "arguments": {}}
        cases = [
            b"not json", b"[]", b'{"version":1,"version":1,"operation":"catalog","authorization":"' + TOKEN.encode() + b'"}',
            {"version": 2, "operation": "catalog", "authorization": TOKEN},
            {"version": True, "operation": "catalog", "authorization": TOKEN},
            {"version": 1, "operation": "catalog", "authorization": TOKEN, "tool": "x"},
            {"version": 1, "operation": "catalog", "authorization": TOKEN, "client_id": "claude-remote"},
            {"version": 1, "operation": "catalog", "authorization": TOKEN, "headers": {"Host": "x"}},
            {"version": 1, "operation": "catalog", "authorization": TOKEN, "url": "http://evil"},
            {"version": 1, "operation": "delete", "authorization": TOKEN},
            {"version": 1, "operation": {}, "authorization": TOKEN}, {"version": 1, "operation": [], "authorization": TOKEN},
            {"version": 1, "operation": None, "authorization": TOKEN}, {"version": 1, "operation": 1, "authorization": TOKEN},
            {"version": 1, "operation": "catalog", "authorization": "Basic abc"},
            {"version": 1, "operation": "catalog", "authorization": TOKEN + "\r\nX-Okwhip-Remote-Client: codex-remote"},
            {**call, "tool": "Bad-Tool"}, {**call, "tool": "a" * 65}, {**call, "arguments": []}, {**call, "arguments": "x"},
            {k: v for k, v in call.items() if k != "arguments"},
            b'{"version":1,"operation":"call","authorization":"' + TOKEN.encode() + b'","tool":"x","arguments":{"n":NaN}}',
            b'{"version":1,"operation":"call","authorization":"' + TOKEN.encode() + b'","tool":"x","arguments":{"n":1e400}}',
            {**call, "arguments": {"blob": "x" * (64 * 1024)}},
            b"{" * 5000,
            b"\xff\xfe",
        ]
        for case in cases:
            with self.subTest(case=str(case)[:60]):
                self.assert_refused(case)
        self.assert_refused(b" " * (80 * 1024 + 1))

    def test_unavailable(self):
        good = {"version": 1, "operation": "catalog", "authorization": TOKEN}
        for reply in ((200, b"not json"), (200, b'{"a":1,"a":2}'), (302, b"")):
            self.state["reply"] = reply
            code, out, err = self.run_relay(good)
            self.assertEqual((code, out, err), (69, b"", b"okwhip MCP relay: backend unavailable.\n"))
        code, out, _ = self.run_relay(good, path=os.path.join(self.tmp.name, "missing.sock"))
        self.assertEqual((code, out), (69, b""))

    def test_response_limit(self):
        good = {"version": 1, "operation": "catalog", "authorization": TOKEN}
        big = b'{"x":"' + b"a" * (relay.RESPONSE_LIMIT - 8) + b'"}'
        self.state["reply"] = (200, big)
        code, out, _ = self.run_relay(good)
        self.assertEqual(code, 0)
        self.assertLessEqual(len(out), relay.RESPONSE_LIMIT + 64)
        self.state["reply"] = (200, big + b" " * 16)
        code, out, _ = self.run_relay(good)
        self.assertEqual((code, out), (69, b""))

    def test_installed_shape(self):
        text = RELAY.read_text()
        self.assertTrue(text.startswith("#!/usr/bin/python3 -I\n"))
        self.assertEqual(relay.SOCKET, "/run/okwhip-mcp/agent.sock")
        self.assertNotIn("subprocess", text)
        self.assertNotIn("os.system", text)
        self.assertEqual(RELAY.stat().st_mode & 0o777, 0o755)


if __name__ == "__main__":
    unittest.main()
