"""Local U3 browser fixture: original Vue, real JWT/Go/isolated PostgreSQL.

No mail/AI engine is running. Only exact sourcing paths reach Go; original
non-sourcing pages use the existing read-only synthetic preview inventory.
"""
import functools
import http.client
import importlib.util
import os
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

spec = importlib.util.spec_from_file_location(
    'um_acceptance', Path(__file__).with_name('acceptance-ui.py'))
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)

SOURCE_PREFIX = '/api/okwhip/v1/sourcing/'
SOURCE_ACTIONS = {
    'strategies/list', 'strategies/get', 'strategies/create', 'strategies/update',
    'companies/list', 'companies/get', 'companies/create', 'companies/update',
    'companies/exclude', 'companies/approve', 'contacts/add', 'evidence/add',
    'imports/preview', 'imports/commit',
    'search/start', 'search/get', 'search/results', 'search/provider_status',
    'search/discover', 'search/discovery_get',
    'ai/start', 'ai/get', 'ai/result', 'ai/cancel', 'ai/metadata',
}
BODY_LIMIT = 4 * 1024 * 1024
LABEL = 'U3 本机合成验收 · 真 Go / 隔离 PostgreSQL · 不发送邮件'


class Handler(base.AcceptanceHandler):
    def do_POST(self):
        if not self.local_request():
            return
        if not urlsplit(self.path).path.startswith(SOURCE_PREFIX):
            return super().do_POST()
        lengths = self.headers.get_all('Content-Length', [])
        if len(lengths) != 1 or not re.fullmatch(r'[0-9]+', lengths[0]):
            self.close_connection = True
            return self.reply(400, None, LABEL)
        length = int(lengths[0])
        if length > BODY_LIMIT:
            self.close_connection = True
            return self.reply(413, None, LABEL)
        raw = self.rfile.read(length)
        if len(raw) != length:
            self.close_connection = True
            return self.reply(400, None, LABEL)
        self.forward_source(raw)

    def api(self, params):
        parsed = urlsplit(self.path)
        if parsed.path.startswith(SOURCE_PREFIX):
            return self.reply(405, None, LABEL)
        if self.command == 'GET' and parsed.path == '/api/settings/get_version':
            return self.reply(200, {
                'version': '4.9 · U3 本机合成验收', 'okwhip_u1_enabled': True,
                'okwhip_u3_enabled': True, 'okwhip_mcp_enabled': False,
                'okwhip_u2_enabled': False,
                'okwhip_search_enabled': os.environ.get('BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED') == 'true',
                'okwhip_u5_enabled': os.environ.get('BILLIONMAIL_OKWHIP_U5_ENABLED') == 'true',
            }, LABEL)
        return super().api(params)

    def forward_source(self, raw):
        parsed = urlsplit(self.path)
        action = parsed.path.removeprefix(SOURCE_PREFIX)
        if (parsed.query or parsed.fragment or action not in SOURCE_ACTIONS or
                len(raw) > BODY_LIMIT or self.command != 'POST'):
            return self.reply(400, None, LABEL)
        headers = {'Content-Type': 'application/json'}
        authorization = self.headers.get('Authorization')
        if authorization is not None:
            headers['Authorization'] = authorization
        connection = http.client.HTTPConnection(
            '127.0.0.1', self.server.owner_port, timeout=25)
        try:
            connection.request('POST', parsed.path, body=raw, headers=headers)
            response = connection.getresponse()
            body = response.read(16 * 1024 * 1024 + 1)
            if 300 <= response.status < 400 or len(body) > 16 * 1024 * 1024:
                raise ValueError('response refused')
            self.send_response(response.status)
            self.send_header('Content-Type', 'application/json; charset=utf-8')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (OSError, ValueError, http.client.HTTPException):
            self.close_connection = True
            self.reply(502, None, '合成 Go 服务不可用；请核对记录后再重试')
        finally:
            connection.close()


def main():
    try:
        port, jwt = base.load_manifest(os.environ['UM_ACCEPTANCE_MANIFEST'])
        root = base.FRONTEND / 'dist-local-preview'
        if not (root / 'index.html').is_file():
            raise ValueError('fixture build required')
        handler = functools.partial(Handler, directory=str(root))
        with base.AcceptanceServer(('127.0.0.1', 4360), handler, port, jwt) as server:
            server.serve_forever()
    except (KeyError, OSError, ValueError, TypeError):
        sys.stderr.write('U3 local preview failed to start.\n')
        raise SystemExit(1) from None


if __name__ == '__main__':
    main()
