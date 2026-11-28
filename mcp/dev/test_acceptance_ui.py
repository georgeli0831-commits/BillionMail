"""Boundary checks with ephemeral local stubs; no PG, credentials or desktops."""
import functools
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import threading
import unittest

SPEC = importlib.util.spec_from_file_location('acceptance_ui', Path(__file__).with_name('acceptance-ui.py'))
UI = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(UI)


class OwnerStub(BaseHTTPRequestHandler):
    calls = []
    redirect = False

    def log_message(self, *_args):
        pass

    def do_GET(self):
        self.respond()

    def do_POST(self):
        self.respond()

    def respond(self):
        raw = self.rfile.read(int(self.headers.get('Content-Length', 0)))
        self.calls.append((self.command, self.path, dict(self.headers), raw))
        status = 302 if self.redirect else (200 if self.headers.get('Authorization') else 401)
        body = b'{"success":true,"data":{"clients":[]}}'
        self.send_response(status)
        self.send_header('Location', 'http://example.invalid/must-not-follow')
        self.send_header('Set-Cookie', 'must-not-forward=yes')
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class AcceptanceBoundaries(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.owner = ThreadingHTTPServer(('127.0.0.1', 0), OwnerStub)
        cls.owner_thread = threading.Thread(target=cls.owner.serve_forever, daemon=True)
        cls.owner_thread.start()

    @classmethod
    def tearDownClass(cls):
        cls.owner.shutdown()
        cls.owner.server_close()
        cls.owner_thread.join()

    def setUp(self):
        OwnerStub.calls.clear()
        OwnerStub.redirect = False
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        (self.root / 'index.html').write_text('<html><body>local fixture</body></html>')
        handler = functools.partial(UI.AcceptanceHandler, directory=str(self.root))
        self.server = UI.AcceptanceServer(('127.0.0.1', 0), handler,
                                          self.owner.server_port, 'synthetic.ui.session')
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()
        self.temp.cleanup()

    def request(self, method, path, body=None, headers=None):
        client = http.client.HTTPConnection('127.0.0.1', self.server.server_port, timeout=3)
        try:
            client.request(method, path, body=body, headers=headers or {})
            response = client.getresponse()
            return response.status, dict(response.getheaders()), response.read()
        finally:
            client.close()

    def test_owner_auth_and_body_pass_unchanged_without_cookie(self):
        raw = b'{"confirm":false,"confirm":true,"unexpected":"refuse-in-go"}'
        status, headers, _ = self.request('POST', '/api/okwhip/v1/mcp/issue', raw,
                                         {'Authorization': 'Bearer caller-verbatim', 'Cookie': 'local=only'})
        self.assertEqual(status, 200)
        method, path, received, body = OwnerStub.calls[-1]
        self.assertEqual((method, path, body), ('POST', '/api/okwhip/v1/mcp/issue', raw))
        self.assertEqual(received.get('Authorization'), 'Bearer caller-verbatim')
        self.assertNotIn('Cookie', received)
        self.assertNotIn('Set-Cookie', headers)
        self.assertNotIn('Location', headers)
        self.assertEqual(headers['Cache-Control'], 'no-store')
        self.assertEqual(headers['Referrer-Policy'], 'no-referrer')

    def test_missing_auth_is_not_promoted_and_redirects_are_refused(self):
        self.assertEqual(self.request('GET', '/api/okwhip/v1/mcp/clients')[0], 401)
        self.assertNotIn('Authorization', OwnerStub.calls[-1][2])
        OwnerStub.redirect = True
        self.assertEqual(self.request('GET', '/api/okwhip/v1/mcp/clients',
                                      headers={'Authorization': 'Bearer caller'})[0], 502)
        self.assertEqual(len(OwnerStub.calls), 2)

    def test_only_exact_routes_and_local_origins_reach_owner(self):
        cases = [
            ('POST', '/api/okwhip/v1/mcp/send', b'{}', {}, 405),
            ('POST', '/api/okwhip/v1/suppressions/add', b'{}', {}, 405),
            ('POST', '/api/batch_mail/task/send', b'{}', {}, 405),
            ('GET', '/api/okwhip/v1/mcp/clients?target=x', None, {}, 400),
            ('GET', 'http://example.invalid/api/okwhip/v1/mcp/clients', None, {}, 400),
            ('GET', '/api/okwhip/v1/mcp/clients', None, {'Origin': 'http://example.invalid'}, 403),
            ('GET', '/api/okwhip/v1/mcp/clients', None, {'Host': 'example.invalid'}, 421),
            ('POST', '/api/okwhip/v1/mcp/issue', b' ' * 4097, {}, 413),
        ]
        for method, path, body, headers, expected in cases:
            with self.subTest(path=path, expected=expected):
                self.assertEqual(self.request(method, path, body, headers)[0], expected)
        self.assertEqual(OwnerStub.calls, [])

    def test_synthetic_login_version_banner_and_read_only_navigation(self):
        body = json.dumps({'username': 'preview', 'password': 'synthetic-preview',
                           'validate_code': '', 'validate_code_id': ''}).encode()
        status, headers, response = self.request('POST', '/api/login', body)
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(response)['data']['token'], 'synthetic.ui.session')
        self.assertEqual(headers['Cache-Control'], 'no-store')
        self.assertEqual(self.request('POST', '/api/login', b'{"username":"real"}')[0], 401)
        self.assertEqual(self.request('POST', '/api/logout', b'{}',
                                      {'Authorization': 'Bearer synthetic-preview-token'})[0], 200)
        self.assertEqual(self.request('POST', '/api/logout', b'{"force":true}')[0], 400)
        self.assertEqual(self.request('POST', '/api/logout', b'')[0], 400)
        self.assertEqual(self.request('POST', '/api/logout?target=x', b'{}')[0], 400)
        version = json.loads(self.request('GET', '/api/settings/get_version')[2])['data']
        self.assertIs(version['okwhip_mcp_enabled'], True)
        self.assertIs(version['okwhip_u1_enabled'], True)
        self.assertIn('本机合成验收', version['version'])
        self.assertIn('本机合成验收'.encode(), self.request('GET', '/outreach/mcp')[2])
        self.assertEqual(self.request('GET', '/api/batch_mail/task/list')[0], 200)
        self.assertEqual(self.request('POST', '/api/languages/set', b'{"language":"en"}')[0], 405)
        self.assertEqual(OwnerStub.calls, [])

    def test_manifest_is_private_regular_file_and_literal_loopback(self):
        path = self.root / 'private-session.json'
        path.write_text(json.dumps({'owner_origin': 'http://127.0.0.1:12345',
                                    'admin_jwt': 'synthetic.ui.session'}))
        path.chmod(0o600)
        self.assertEqual(UI.load_manifest(str(path))[0], 12345)
        path.chmod(0o644)
        with self.assertRaises(ValueError):
            UI.load_manifest(str(path))
        path.chmod(0o600)
        alias = self.root / 'symlink'
        alias.symlink_to(path)
        with self.assertRaises(OSError):
            UI.load_manifest(str(alias))
        path.write_text(json.dumps({'owner_origin': 'http://localhost:12345/path',
                                    'admin_jwt': 'synthetic.ui.session'}))
        with self.assertRaises(ValueError):
            UI.load_manifest(str(path))


if __name__ == '__main__':
    unittest.main()
