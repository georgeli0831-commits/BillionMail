"""Real loopback sockets, synthetic UI only. Production target is never changed."""
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import threading
import time
import unittest
from unittest.mock import patch

from ui_proxy import UIHandler


class UIProxyTests(unittest.TestCase):
    def test_fixed_target_host_gate_cookies_and_sse_not_buffered(self):
        calls, finish = [], threading.Event()
        class Core(BaseHTTPRequestHandler):
            protocol_version = 'HTTP/1.1'
            def log_message(self, *args): pass
            def do_GET(self):
                calls.append((self.path, self.headers.get('Host'), self.headers.get('Cookie')))
                self.send_response(200)
                self.send_header('Set-Cookie', 'synthetic=1; Secure; HttpOnly; SameSite=Lax')
                self.send_header('Content-Type', 'text/event-stream')
                self.send_header('Connection', 'close')
                self.end_headers()
                self.wfile.write(b'data: first\n\n'); self.wfile.flush()
                finish.wait(2)
                self.wfile.write(b'data: [DONE]\n\n'); self.wfile.flush()
                self.close_connection = True
        core = ThreadingHTTPServer(('127.0.0.1', 0), Core)
        proxy = ThreadingHTTPServer(('127.0.0.1', 0), UIHandler)
        proxy.ui_port = 4361
        for server in (core, proxy):
            threading.Thread(target=server.serve_forever, daemon=True).start()
            self.addCleanup(server.server_close); self.addCleanup(server.shutdown)
        self.addCleanup(finish.set)
        with patch('ui_proxy.CORE', core.server_address):
            connection = http.client.HTTPConnection(*proxy.server_address, timeout=1)
            connection.request('GET', '/events?synthetic=1', headers={'Host': '127.0.0.1:4361', 'Cookie': 'synthetic-input=1'})
            response = connection.getresponse()
            self.assertEqual(response.status, 200)
            self.assertIn('Secure', response.getheader('Set-Cookie'))
            self.assertEqual(response.read(13), b'data: first\n\n')
            self.assertFalse(finish.is_set(), 'UI proxy buffered the SSE response')
            finish.set(); response.read(); response.close(); connection.close()
            for method, target, host in [('GET', '/', 'evil.example'), ('CONNECT', 'example.org:443', '127.0.0.1:4361'),
                                         ('GET', 'http://example.org/', '127.0.0.1:4361'),
                                         ('POST', '/v1/request', '127.0.0.1:4361'), ('GET', '/health', '127.0.0.1:4361')]:
                connection = http.client.HTTPConnection(*proxy.server_address, timeout=1)
                connection.request(method, target, headers={'Host': host})
                response = connection.getresponse()
                self.assertEqual(response.status, 403)
                response.read(); connection.close()
        self.assertEqual(calls, [('/events?synthetic=1', '127.0.0.1:4361', 'synthetic-input=1')])


if __name__ == '__main__':
    unittest.main()
