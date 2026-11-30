"""No proxy/redirect. TLS identity stays the hostname; socket uses checked IP."""
import http.client
import json
import socket
import ssl
import time
import anthropic
from policy import Refused, resolve_public


class PinnedHTTPS(http.client.HTTPSConnection):
    def __init__(self, host, address):
        context = ssl.create_default_context()
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        super().__init__(host, port=443, timeout=30, context=context)
        self.address = address

    def connect(self):
        sock = socket.create_connection((self.address, 443), timeout=3)
        try:
            self.sock = self._context.wrap_socket(sock, server_hostname=self.host)
            self.sock.settimeout(30)
        except Exception:
            sock.close()
            raise


def open_response(op, cancellation=None):
    # All returned addresses must be public, even when the first is usable.
    addresses = resolve_public(op['host'])
    if cancellation is not None:
        cancellation.check()
    connection = PinnedHTTPS(op['host'], addresses[0])
    # A cancellation watcher can close the socket between check() and send().
    # HTTPConnection must never silently establish a second connection then.
    connection.auto_open = 0
    if cancellation is not None:
        cancellation.upstream = connection
    path = op['url'].path or '/'
    if op['url'].query:
        path += '?' + op['url'].query
    headers, body = op['headers'], op['body']
    if op['protocol'] == 'anthropic':
        path, headers, body = anthropic.prepare(op)
    try:
        connection.connect()
        if cancellation is not None:
            cancellation.upstream_socket = connection.sock
            cancellation.check()
        connection.request(op['method'], path, body=body or None, headers=headers)
        response = connection.getresponse()
        if response.getheader('Content-Encoding', '').lower() not in ('', 'identity'):
            raise Refused('ENCODING_REFUSED')
        return connection, response
    except Exception:
        connection.close()
        raise


def chunks(op, response, cancellation=None):
    stream = False
    if op['purpose'] == 'ai' and op['method'] == 'POST':
        stream = bool(json.loads(op['body']).get('stream'))
    if stream:
        if 'text/event-stream' not in response.getheader('Content-Type', '').lower():
            raise Refused('SSE_RESPONSE_REQUIRED')
        if op['protocol'] == 'anthropic':
            yield from anthropic.stream_events(response, cancellation)
            return
        reader = response.readline
    else:
        reader = response.read1
    total, deadline = 0, time.monotonic() + 90
    parts = []
    while True:
        if cancellation is not None:
            cancellation.check()
        if time.monotonic() > deadline:
            raise Refused('UPSTREAM_DEADLINE')
        part = reader(65536)
        if not part:
            break
        total += len(part)
        if total > 8 << 20:
            raise Refused('RESPONSE_LIMIT')
        if op['protocol'] == 'anthropic' and op['method'] == 'POST':
            parts.append(part)
        else:
            yield part
    if op['protocol'] == 'anthropic' and op['method'] == 'POST':
        yield anthropic.completion(b''.join(parts))
