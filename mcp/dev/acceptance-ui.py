"""Manual local desktop acceptance UI; only three owner routes reach isolated Go."""
import functools
import http.client
import io
import json
import os
from pathlib import Path
import re
import stat
import sys
from urllib.parse import urlsplit

PROJECT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(PROJECT / 'core/frontend/qa/local-preview'))
from fixtures import fixture_read  # noqa: E402
from server import FRONTEND, LANGUAGES, PreviewHandler, PreviewServer  # noqa: E402
from u2_fixture import u2_read  # noqa: E402

OWNER_ROUTES = {('GET', '/api/okwhip/v1/mcp/clients'),
                ('POST', '/api/okwhip/v1/mcp/issue'),
                ('POST', '/api/okwhip/v1/mcp/revoke')}
LABEL = '本机合成验收；临时隔离数据库，无真实邮件、AI或客户数据'


def load_manifest(path):
    """The JWT is never placed in argv, environment, logs or public evidence."""
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, 'rb') as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or
                stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > 8192):
            raise ValueError('private manifest required')
        data = json.load(stream)
    if not isinstance(data, dict) or set(data) != {'owner_origin', 'admin_jwt'}:
        raise ValueError('invalid private manifest')
    match = re.fullmatch(r'http://127\.0\.0\.1:([1-9][0-9]{0,4})', data['owner_origin'])
    if not match or not 1 <= int(match[1]) <= 65535:
        raise ValueError('invalid isolated owner origin')
    if not isinstance(data['admin_jwt'], str) or not re.fullmatch(
            r'[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+', data['admin_jwt']):
        raise ValueError('invalid synthetic owner session')
    return int(match[1]), data['admin_jwt']


class AcceptanceServer(PreviewServer):
    def __init__(self, address, handler, owner_port, admin_jwt):
        self.owner_port = owner_port
        self.admin_jwt = admin_jwt
        super().__init__(address, handler)

    def handle_error(self, request, client_address):
        # Avoid default traceback/request details, including secret responses.
        pass


class AcceptanceHandler(PreviewHandler):
    def setup(self):
        super().setup()
        self.connection.settimeout(12)

    def log_message(self, *_args):
        pass

    def send_head(self):
        if self.path != '/index.html':
            return super().send_head()
        body = (Path(self.directory) / 'index.html').read_bytes()
        badge = ('<aside aria-label="本机合成验收" style="position:fixed;right:12px;'
                 'bottom:12px;z-index:2147483647;background:#663c00;color:white;'
                 'padding:8px 12px;border-radius:4px;font:14px sans-serif">'
                 '本机合成验收 · 隔离数据库 · 不发送邮件</aside>').encode()
        body = body.replace(b'</body>', badge + b'</body>')
        self.send_response(200)
        self.send_header('Content-Type', 'text/html; charset=utf-8')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        return io.BytesIO(body)

    def end_headers(self):
        self.send_header('Referrer-Policy', 'no-referrer')
        self.send_header('X-UM-Desktop-Acceptance', 'synthetic')
        super().end_headers()

    def local_request(self):
        parsed = urlsplit(self.path)
        if (parsed.scheme or parsed.netloc or parsed.fragment or
                len(self.headers.get_all('Host', [])) != 1 or
                len(self.headers.get_all('Origin', [])) > 1 or
                len(self.headers.get_all('Authorization', [])) > 1 or
                self.headers.get('Transfer-Encoding') is not None):
            self.close_connection = True
            self.reply(400, None, LABEL)
            return False
        return super().local_request()

    def do_POST(self):
        if not self.local_request():
            return
        lengths = self.headers.get_all('Content-Length', [])
        try:
            if len(lengths) != 1 or not re.fullmatch(r'[0-9]+', lengths[0]):
                raise ValueError('length required')
            length = int(lengths[0])
        except ValueError:
            self.close_connection = True
            self.reply(400, None, LABEL)
            return
        if length > 4096:
            self.close_connection = True
            self.reply(413, None, LABEL)
            return
        raw = self.rfile.read(length)
        if len(raw) != length:
            self.close_connection = True
            self.reply(400, None, LABEL)
            return
        # Owner bodies pass through unchanged, preserving Go's strict JSON and
        # idempotency validation, including duplicate/unknown-key refusals.
        parsed = urlsplit(self.path)
        if (self.command, parsed.path) in OWNER_ROUTES:
            self.forward_owner(raw)
            return
        if parsed.path == '/api/logout' and raw.strip() != b'{}':
            self.reply(400, None, LABEL)
            return
        try:
            params = json.loads(raw or b'{}')
            if not isinstance(params, dict):
                raise ValueError('object required')
        except (ValueError, UnicodeDecodeError):
            self.reply(400, None, LABEL)
            return
        self.api(params)

    def api(self, params):
        parsed = urlsplit(self.path)
        path = parsed.path
        if (self.command, path) in OWNER_ROUTES:
            self.forward_owner(b'')
            return
        if path.startswith('/api/okwhip/v1/mcp/'):
            self.reply(405, None, LABEL)
        elif self.command == 'GET' and path == '/api/settings/get_version':
            self.reply(200, {'version': '4.9 · 本机合成验收', 'okwhip_u1_enabled': True,
                             'okwhip_mcp_enabled': True, 'okwhip_u2_enabled': True}, LABEL)
        elif self.command == 'GET' and path == '/api/languages/get':
            self.reply(200, {'current_language': 'zh', 'available_languages': LANGUAGES}, LABEL)
        elif self.command == 'POST' and path == '/api/login':
            if (parsed.query or params.get('username') != 'preview' or
                    params.get('password') != 'synthetic-preview' or
                    set(params) - {'username', 'password', 'validate_code', 'validate_code_id'} or
                    any(params.get(key, '') != '' for key in ('validate_code', 'validate_code_id'))):
                self.reply(401, None, '仅接受本机合成验收账号')
                return
            self.reply(200, {'token': self.server.admin_jwt,
                             'refresh_token': '', 'ttl': 4 * 3600}, LABEL)
        elif self.command == 'POST' and path == '/api/logout':
            if parsed.query or params:
                self.reply(400, None, LABEL)
                return
            # The original UI clears its stored synthetic session only after
            # success. This is local UI session housekeeping, not a Go call.
            self.reply(200, None, '已退出本机合成会话；仅由界面清除本机会话')
        else:
            # These are the existing allowlisted read fixtures. No U1/UM memory
            # mutation handler is attached and no other route is forwarded.
            data = u2_read(self.command, path, params)
            found = data is not None
            if not found:
                found, data = fixture_read(self.command, path, params)
            self.reply(200 if found else (404 if self.command == 'GET' else 405), data, LABEL)

    def forward_owner(self, raw):
        parsed = urlsplit(self.path)
        if (parsed.query or (self.command, parsed.path) not in OWNER_ROUTES or
                len(raw) > 4096 or (self.command == 'GET' and
                                  self.headers.get('Content-Length') not in (None, '0'))):
            self.reply(400, None, LABEL)
            return
        # Never replace absent/invalid caller authorization with admin_jwt.
        # Cookies, redirects, caller URLs and other headers are not forwarded.
        headers = {'Content-Type': 'application/json'}
        authorization = self.headers.get('Authorization')
        if authorization is not None:
            headers['Authorization'] = authorization
        connection = http.client.HTTPConnection('127.0.0.1', self.server.owner_port, timeout=10)
        try:
            connection.request(self.command, parsed.path, body=raw or None, headers=headers)
            response = connection.getresponse()
            body = response.read(1024 * 1024 + 1)
            if 300 <= response.status < 400 or len(body) > 1024 * 1024:
                raise ValueError('owner response refused')
            self.send_response(response.status)
            self.send_header('Content-Type', 'application/json; charset=utf-8')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (OSError, ValueError, http.client.HTTPException):
            self.close_connection = True
            self.reply(502, None, '本机合成验收服务不可用；未确认任何写入结果')
        finally:
            connection.close()


def main():
    try:
        owner_port, admin_jwt = load_manifest(os.environ['UM_ACCEPTANCE_MANIFEST'])
        root = FRONTEND / 'dist-local-preview'
        if not (root / 'index.html').is_file():
            raise ValueError('build required')
        handler = functools.partial(AcceptanceHandler, directory=str(root))
        with AcceptanceServer(('127.0.0.1', 4360), handler, owner_port, admin_jwt) as server:
            # The parent emits the only ready message after unauthenticated
            # UI/Go/Node probes; this process never prints private values.
            server.serve_forever()
    except (KeyError, OSError, ValueError, TypeError):
        sys.stderr.write('UM local acceptance UI failed to start.\n')
        raise SystemExit(1) from None


if __name__ == '__main__':
    main()
