"""Serve only a local synthetic frontend build; never forward network requests."""
import argparse
import functools
import json
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlsplit

from fixtures import IMAGE, fixture_read

FRONTEND = Path(__file__).resolve().parents[2]
LANGUAGES = [{'name': name, 'cn': title, 'local_name': title}
             for name, title in [('zh', '简体中文'), ('en', 'English'), ('ja', '日本語'),
                                 ('de', 'Deutsch'), ('tr', 'Türkçe')]]
POLICY = ("default-src 'self'; connect-src 'self'; img-src 'self' data: blob:; "
          "font-src 'self' data:; style-src 'self' 'unsafe-inline'; "
          "script-src 'self' 'unsafe-eval'; worker-src 'self' blob:; "
          "frame-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'")


class PreviewServer(ThreadingHTTPServer):
    daemon_threads = True
    language = 'zh'
    u1_preview = None
    u2_preview = False
    um_preview = None


class PreviewHandler(SimpleHTTPRequestHandler):
    def __init__(self, *args, directory=None, **kwargs):
        super().__init__(*args, directory=directory, **kwargs)

    def end_headers(self):
        self.send_header('Content-Security-Policy', POLICY)
        self.send_header('X-Content-Type-Options', 'nosniff')
        self.send_header('Cache-Control', 'no-store')
        super().end_headers()

    def log_message(self, fmt, *args):
        # Paths/status only: never record bodies, headers, tokens or passwords.
        print(json.dumps({'fixture': True, 'method': self.command,
                          'path': urlsplit(self.path).path,
                          'status': args[1] if len(args) > 1 else ''}), flush=True)

    def local_request(self):
        port = self.server.server_port
        allowed = {f'127.0.0.1:{port}', f'localhost:{port}'}
        if self.headers.get('Host') not in allowed:
            self.reply(421, None, '仅允许本机合成预览')
            return False
        origin = self.headers.get('Origin')
        if origin and origin not in {f'http://{host}' for host in allowed}:
            self.reply(403, None, '拒绝跨站预览请求')
            return False
        return True

    def reply(self, status, data, message='本地合成预览，无真实业务操作'):
        body = json.dumps({'code': 0 if status == 200 else status,
                           'success': status == 200, 'data': data, 'msg': message,
                           'fixture': True}, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json; charset=utf-8')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        if self.command != 'HEAD':
            self.wfile.write(body)

    def api(self, params):
        path = urlsplit(self.path).path
        if self.server.um_preview is not None:
            result = self.server.um_preview.api(self.command, path, params,
                                                self.headers.get('Authorization'))
            if result is not None:
                self.reply(*result)
                return
        if self.server.u2_preview:
            from u2_fixture import u2_read
            data = u2_read(self.command, path, params)
            if data is not None:
                self.reply(200, data)
                return
        if self.server.u1_preview is not None:
            result = self.server.u1_preview.api(self.command, path, params,
                                                self.headers.get('Authorization'))
            if result is not None:
                self.reply(*result)
                return
        if self.command == 'GET' and path == '/api/languages/get':
            self.reply(200, {'current_language': self.server.language,
                             'available_languages': LANGUAGES})
        elif self.command == 'POST' and path == '/api/languages/set':
            language = params.get('language')
            if language not in {'zh', 'en', 'ja', 'de', 'tr'}:
                self.reply(400, None, '无效的预览语言')
                return
            self.server.language = language
            self.reply(200, None, '仅修改本次本地预览进程的语言')
        elif self.command == 'POST' and path == '/api/login':
            if params.get('username') != 'preview' or params.get('password') != 'synthetic-preview':
                self.reply(401, None, '预览账号：preview；密码：synthetic-preview')
                return
            self.reply(200, {'token': 'synthetic-preview-token',
                             'refresh_token': 'synthetic-preview-refresh', 'ttl': 86400})
        elif self.command == 'POST' and path == '/api/logout':
            self.reply(200, None)
        else:
            found, data = fixture_read(self.command, path, params)
            if found:
                self.reply(200, data)
            else:
                self.reply(405 if self.command != 'GET' else 404, None,
                           '本地预览拒绝此操作；不发送、不保存、不连接任何真实服务')

    def do_GET(self):
        if not self.local_request():
            return
        parsed = urlsplit(self.path)
        if parsed.path.startswith('/api/'):
            self.api({key: values[-1] for key, values in parse_qs(parsed.query).items()})
            return
        if parsed.path == '/fixture-image.svg':
            body = IMAGE.encode()
            self.send_response(200)
            self.send_header('Content-Type', 'image/svg+xml; charset=utf-8')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            if self.command != 'HEAD':
                self.wfile.write(body)
            return
        # Deny traversal/symlinks and never list directories or expose sources.
        candidate = (Path(self.directory) / unquote(parsed.path).lstrip('/')).resolve()
        try:
            candidate.relative_to(Path(self.directory).resolve())
        except ValueError:
            self.reply(403, None)
            return
        if candidate.is_file():
            super().do_GET()
        elif '.' not in Path(parsed.path).name:
            self.path = '/index.html'
            super().do_GET()
        else:
            self.reply(404, None, '本地预览资源不存在')

    def do_HEAD(self):
        if not self.local_request():
            return
        self.reply(405, None)

    def do_POST(self):
        if not self.local_request():
            return
        try:
            length = int(self.headers.get('Content-Length', '0'))
        except ValueError:
            self.reply(400, None)
            return
        if length < 0 or length > 16384:
            self.reply(413, None)
            return
        try:
            params = json.loads(self.rfile.read(length) or b'{}')
            if not isinstance(params, dict):
                raise ValueError('object required')
        except (ValueError, UnicodeDecodeError):
            self.reply(400, None)
            return
        self.api(params)

    def do_PUT(self):
        self.reply(405, None)

    do_DELETE = do_PUT
    do_PATCH = do_PUT


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--port', type=int, default=4360)
    parser.add_argument('--dist', type=Path, default=FRONTEND / 'dist-local-preview')
    parser.add_argument('--u1', action='store_true',
                        help='启用仅存于内存、仅接受 example.invalid 的合成禁止联系演示')
    parser.add_argument('--u2', action='store_true',
                        help='启用只读的正文退订提示合成预览')
    parser.add_argument('--um', action='store_true',
                        help='启用仅存于内存的 MCP 业主页面合成预览，不产生可认证密钥')
    parser.add_argument('--um-state', default='ready',
                        choices=['ready', 'disabled', 'forbidden', 'unavailable'])
    args = parser.parse_args()
    root = args.dist.resolve()
    root.relative_to(FRONTEND)
    if not (root / 'index.html').is_file():
        parser.error('先构建独立 dist-local-preview；不运行默认上游开发代理')
    handler = functools.partial(PreviewHandler, directory=str(root))
    with PreviewServer(('127.0.0.1', args.port), handler) as server:
        server.u2_preview = args.u2
        if args.um:
            from um_fixture import McpPreview
            server.um_preview = McpPreview(args.um_state)
        if args.u1 or args.um:
            from u1_fixture import SuppressionPreview
            server.u1_preview = SuppressionPreview()
        print(f'仅本机合成预览：http://127.0.0.1:{args.port}；无真实邮件/AI/客户数据', flush=True)
        server.serve_forever()


if __name__ == '__main__':
    main()
