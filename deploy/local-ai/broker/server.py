"""Private structured HTTPS broker for the separate local functional profile."""
import hmac
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import stat
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from policy import Refused, operation
from upstream import open_response, chunks
from cancellation import Cancellation
from mail_operations import limit_response, quota_response_headers
from ui_proxy import make_server

SLOTS = threading.BoundedSemaphore(4)


def secret(path):
    if not path or not os.path.isabs(path):
        raise ValueError('absolute broker token file required')
    before = os.lstat(path)
    if not stat.S_ISREG(before.st_mode) or stat.S_IMODE(before.st_mode) != 0o600:
        raise ValueError('private token file required')
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, 'r') as file:
        actual = os.fstat(file.fileno())
        if (before.st_dev, before.st_ino) != (actual.st_dev, actual.st_ino):
            raise ValueError('token file changed')
        value = file.read(66).strip()
    if not re.fullmatch('[a-f0-9]{64}', value):
        raise ValueError('invalid broker token')
    return value


class Handler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def setup(self):
        super().setup()
        self.connection.settimeout(5)

    def log_message(self, *args):
        pass  # Never log URLs, bodies, authorization, keys or provider errors.

    def reply(self, status, code, mail_limit='', headers=()):
        data = {'error': {'type': 'local_broker', 'message': code}}
        if mail_limit:
            data['name'] = mail_limit
        body = json.dumps(data).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store')
        for key, value in headers:
            self.send_header(key, value)
        self.send_header('Connection', 'close')
        self.end_headers()
        self.wfile.write(body)
        self.close_connection = True

    def do_GET(self):
        if self.path == '/health' and self.peer() in self.server.core_ips | {'127.0.0.1', '::1'}:
            self.reply(200, 'ready')
        else:
            self.reply(403, 'OPERATION_REFUSED')

    def do_CONNECT(self):
        self.reply(405, 'TUNNELS_DISABLED')

    def do_POST(self):
        workspace = getattr(self.server, 'workspace', None)
        if workspace is not None and self.path in workspace.routes:
            return workspace.handle(self)
        if self.path != '/v1/request' or self.peer() not in self.server.core_ips:
            return self.reply(403, 'OPERATION_REFUSED')
        if not hmac.compare_digest(self.headers.get('Authorization', ''), 'Bearer ' + self.server.token):
            return self.reply(403, 'AUTHENTICATION_REQUIRED')
        if self.headers.get('Transfer-Encoding') or self.headers.get_content_type() != 'application/json':
            return self.reply(400, 'JSON_REQUIRED')
        try:
            length = int(self.headers.get('Content-Length', '-1'))
            if not 0 < length <= 3 << 20:
                raise ValueError()
        except ValueError:
            return self.reply(413, 'REQUEST_LIMIT')
        if not SLOTS.acquire(blocking=False):
            return self.reply(429, 'LOCAL_CONCURRENCY_LIMIT')
        upstream, response, sent, cancellation = None, None, False, None
        self.connection.settimeout(5)
        try:
            data = json.loads(self.rfile.read(length))
            op = operation(data, self.server.catalog)
            cancellation = Cancellation(self.connection)
            cancellation.start()
            upstream, response = open_response(op, cancellation)
            mail_headers = quota_response_headers(response) if op['purpose'] == 'mail' else []
            if op['purpose'] == 'mail' and response.status == 429:
                name, headers = limit_response(response)
                return self.reply(429, 'PROVIDER_HTTP_429', name, [*mail_headers, *headers])
            if response.status >= 400:
                return self.reply(response.status if response.status <= 599 else 502, 'PROVIDER_HTTP_' + str(response.status),
                                  headers=mail_headers)
            content_type = response.getheader('Content-Type', 'application/octet-stream')
            if len(content_type) > 256 or '\r' in content_type or '\n' in content_type:
                raise Refused('INVALID_CONTENT_TYPE')
            self.send_response(response.status)
            self.send_header('Content-Type', content_type)
            for key, value in mail_headers:
                self.send_header(key, value)
            location = response.getheader('Location')
            if location and len(location) <= 8192 and not any(c in location for c in '\r\n'):
                self.send_header('Location', location)
            self.send_header('Transfer-Encoding', 'chunked')
            self.send_header('Cache-Control', 'no-store')
            self.send_header('Connection', 'close')
            self.end_headers()
            sent = True
            for part in chunks(op, response, cancellation):
                if part:
                    self.wfile.write(('%x\r\n' % len(part)).encode() + part + b'\r\n')
                    self.wfile.flush()
            self.wfile.write(b'0\r\n\r\n')
            self.wfile.flush()
        except Refused as error:
            if not sent:
                self.reply(403, str(error))
        except (OSError, ValueError, KeyError, TypeError):
            if not sent:
                self.reply(502, 'PROVIDER_UNAVAILABLE')
        finally:
            self.close_connection = True
            if cancellation is not None:
                cancellation.close()
            if upstream is not None:
                upstream.close()
            if response is not None:
                response.close()
            SLOTS.release()

    do_PUT = do_CONNECT
    do_DELETE = do_CONNECT
    do_PATCH = do_CONNECT

    def peer(self):
        address = ipaddress.ip_address(self.client_address[0])
        return str(address.ipv4_mapped or address) if isinstance(address, ipaddress.IPv6Address) else str(address)


class BrokerServer(ThreadingHTTPServer):
    address_family = socket.AF_INET6

    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
        super().server_bind()


def main():
    token = secret(os.environ.get('BILLIONMAIL_AI_BROKER_TOKEN_FILE'))
    catalog_path = os.environ.get('BILLIONMAIL_AI_PROVIDER_CATALOG', '/opt/billionmail/local-ai/providers.json')
    catalog = json.loads(Path(catalog_path).read_text())
    core_ips = set(os.environ.get('BILLIONMAIL_AI_BROKER_CORE_IPS', '').split(','))
    if not core_ips or any(not ipaddress.ip_address(ip).is_private for ip in core_ips):
        raise ValueError('exact private core addresses required')
    with BrokerServer(('::', 8088), Handler) as server, make_server() as ui:
        server.daemon_threads = True
        server.token, server.catalog, server.core_ips = token, catalog, core_ips
        if os.environ.get('BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED') == 'true':
            from outreach_smtp import configured
            server.workspace = configured(secret, token)
        threading.Thread(target=ui.serve_forever, daemon=True).start()
        server.serve_forever()


if __name__ == '__main__':
    main()
