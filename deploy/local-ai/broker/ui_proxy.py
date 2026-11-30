"""Loopback-published UI entry. One fixed private target; never a forward proxy."""
import http.client
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from cancellation import Cancellation

CORE = ('172.29.253.12', 80)
HOP = {'connection', 'keep-alive', 'proxy-authenticate', 'proxy-authorization',
       'te', 'trailer', 'transfer-encoding', 'upgrade'}


def ui_port():
    value = os.environ.get('BILLIONMAIL_LOCAL_UI_PORT', '4361')
    if not value.isdecimal() or not 1024 <= int(value) <= 65535:
        raise ValueError('invalid loopback UI port')
    return int(value)


class UIHandler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def setup(self):
        super().setup()
        self.connection.settimeout(10)

    def log_message(self, *args):
        pass

    def refuse(self, status=403):
        self.send_response(status)
        self.send_header('Content-Length', '0')
        self.send_header('Connection', 'close')
        self.end_headers()
        self.close_connection = True

    def proxy(self):
        allowed = {f'127.0.0.1:{self.server.ui_port}', f'localhost:{self.server.ui_port}',
                   f'[::1]:{self.server.ui_port}'}
        # Validate the browser authority before touching the private application.
        if self.headers.get_all('Host', []) not in [[host] for host in allowed]:
            return self.refuse()
        if not self.path.startswith('/') or self.path.startswith('//') or any(c in self.path for c in '\r\n#'):
            return self.refuse()
        if self.path.split('?', 1)[0] in {'/v1/request', '/health'}:
            return self.refuse()
        if self.headers.get('Transfer-Encoding') or len(self.headers.get_all('Content-Length', [])) > 1:
            return self.refuse(400)
        try:
            length = int(self.headers.get('Content-Length', '0'))
            if not 0 <= length <= 8 << 20:
                return self.refuse(413)
        except ValueError:
            return self.refuse(400)
        connection = http.client.HTTPConnection(*CORE, timeout=10)
        cancellation, response, sent = None, None, False
        try:
            body = self.rfile.read(length)
            if len(body) != length:
                return self.refuse(400)
            headers = {key: value for key, value in self.headers.items()
                       if key.lower() not in HOP and not key.lower().startswith('x-forwarded-')}
            headers['Connection'] = 'close'
            cancellation = Cancellation(self.connection, timeout=180)
            cancellation.start()
            cancellation.upstream = connection
            connection.connect()
            cancellation.upstream_socket = connection.sock
            connection.auto_open = 0
            cancellation.check()
            connection.request(self.command, self.path, body=body, headers=headers)
            response = connection.getresponse()
            self.send_response(response.status)
            for key, value in response.getheaders():
                if key.lower() not in HOP | {'content-length'}:
                    self.send_header(key, value)
            self.send_header('Connection', 'close')
            self.end_headers()
            sent = True
            if self.command != 'HEAD':
                total = 0
                while True:
                    cancellation.check()
                    part = response.read1(65536)
                    if not part:
                        break
                    total += len(part)
                    if total > 64 << 20:
                        raise ValueError('UI response limit')
                    self.wfile.write(part)
                    self.wfile.flush()
        except (OSError, ValueError, http.client.HTTPException):
            if not sent:
                self.refuse(502)
        finally:
            self.close_connection = True
            if cancellation is not None:
                cancellation.close()
            if response is not None:
                response.close()
            connection.close()

    do_GET = proxy
    do_POST = proxy
    do_HEAD = proxy
    do_PUT = refuse
    do_DELETE = refuse
    do_PATCH = refuse
    do_CONNECT = refuse
    do_OPTIONS = refuse


def make_server():
    server = ThreadingHTTPServer(('0.0.0.0', 80), UIHandler)
    server.daemon_threads = True
    server.ui_port = ui_port()
    return server
