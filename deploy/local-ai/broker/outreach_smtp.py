"""One authenticated operation for Gmail submission. No arbitrary proxy targets."""
import hmac
import ipaddress
import os
import re
import select
import socket
import threading
import time

from policy import resolve_public

HOST = 'smtp.gmail.com'
PORT = 587
UPGRADE = 'okwhip-smtp-v1'
HEADERS = {'host': 'okwhip-broker', 'connection': 'Upgrade', 'upgrade': UPGRADE, 'content-length': '0'}
SKEW = 15
MAX_STREAM = 1 << 20


def signature(key, direction, proof):
    data = f'{UPGRADE}\n{HOST}:{PORT}\n{direction}\n{proof}'.encode('ascii')
    return hmac.digest(key.encode('ascii'), data, 'sha256').hex()


def open_workspace():
    # All answers are checked, including any address we don't use. Connect
    # by literal IP without a second resolver lookup or environment proxy.
    ip = ipaddress.ip_address(resolve_public(HOST)[0])
    upstream = socket.socket(socket.AF_INET if ip.version == 4 else socket.AF_INET6, socket.SOCK_STREAM)
    try:
        upstream.settimeout(3)
        upstream.connect((str(ip), PORT))
        return upstream
    except Exception:
        upstream.close()
        raise


class Workspace:
    def __init__(self, key):
        if not re.fullmatch('[0-9a-f]{64}', key) or key == '0' * 64:
            raise ValueError('invalid SMTP broker key')
        self.key = key
        self.lock = threading.Lock()
        self.used = {}
        self.slots = threading.BoundedSemaphore(2)

    def authenticate(self, headers):
        # Reject duplicate headers, chunked bodies, extra fields and targets.
        if len(headers) != len(HEADERS) + 1 or any(headers.get(k) != v for k, v in HEADERS.items()):
            return None
        match = re.fullmatch(r'HMAC ([0-9]{10})\.([0-9a-f]{48})\.([0-9a-f]{64})', headers.get('Authorization', ''))
        if not match:
            return None
        stamp, nonce, supplied = match.groups()
        proof = stamp + '.' + nonce
        now = int(time.time())
        if abs(now - int(stamp)) > SKEW or not hmac.compare_digest(signature(self.key, 'open', proof), supplied):
            return None
        with self.lock:
            self.used = {key: expiry for key, expiry in self.used.items() if expiry >= now}
            if nonce in self.used or len(self.used) >= 256:
                return None
            self.used[nonce] = int(stamp) + SKEW
        return signature(self.key, 'ready', proof)

    def handle(self, handler):
        handler.close_connection = True
        if (handler.peer() not in handler.server.core_ips or
                handler.requestline != 'POST /v1/outreach-smtp HTTP/1.1'):
            return handler.reply(403, 'OPERATION_REFUSED')
        proof = self.authenticate(handler.headers)
        if not proof:
            return handler.reply(403, 'AUTHENTICATION_REQUIRED')
        if not self.slots.acquire(blocking=False):
            return handler.reply(429, 'LOCAL_CONCURRENCY_LIMIT')
        upgraded = False
        try:
            with open_workspace() as upstream:
                upgraded = True
                handler.connection.sendall((
                    'HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\n'
                    f'Upgrade: {UPGRADE}\r\nX-OKWhip-Proof: {proof}\r\n\r\n').encode('ascii'))
                relay(handler.connection, upstream)
        except (OSError, ValueError):
            if not upgraded:
                handler.reply(502, 'PROVIDER_UNAVAILABLE')
        finally:
            self.slots.release()


def configured(secret, primary_token):
    if os.environ.get('BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED') != 'true':
        return None
    key = secret(os.environ.get('BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE'))
    if hmac.compare_digest(key, primary_token):
        raise ValueError('dedicated SMTP broker key required')
    return Workspace(key)


def relay(core, upstream):
    # The only cleartext commands allowed are EHLO and STARTTLS. Go verifies
    # the Gmail certificate and authenticates inside its own TLS session.
    deadline = time.monotonic() + 45

    def receive(peer, size):
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise TimeoutError()
        peer.settimeout(min(10, remaining))
        data = peer.recv(size)
        if not data:
            raise ConnectionError()
        return data

    def line(peer):
        data = bytearray()
        while len(data) < 512:
            data.extend(receive(peer, 1))
            if data.endswith(b'\r\n'):
                return bytes(data)
        raise ValueError('SMTP_LINE_LIMIT')

    def reply(code):
        for unused in range(48):
            data = line(upstream)
            if data[:3] != code or data[3:4] not in (b'-', b' ') or not data[:-2].isascii():
                raise ValueError('SMTP_REFUSED')
            core.sendall(data)
            if data[3:4] == b' ':
                return
        raise ValueError('SMTP_REPLY_LIMIT')

    reply(b'220')
    for expected, code in ((b'EHLO okwhiptrade.com\r\n', b'250'), (b'STARTTLS\r\n', b'220')):
        if line(core) != expected:
            raise ValueError('SMTP_COMMAND_REFUSED')
        upstream.sendall(expected)
        reply(code)

    # Only a TLS handshake may follow the upgrade. The broker never sees
    # the app password or plaintext message and never terminates SMTP TLS.
    header = bytearray()
    while len(header) < 5:
        header.extend(receive(core, 5 - len(header)))
    if header[:3] not in (b'\x16\x03\x01', b'\x16\x03\x03') or not 0 < int.from_bytes(header[3:], 'big') <= 16384:
        raise ValueError('TLS_REQUIRED')
    upstream.sendall(header)
    budget = MAX_STREAM
    while budget > 0:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return
        ready, _, _ = select.select([core, upstream], [], [], min(10, remaining))
        if not ready:
            return
        for peer in ready:
            data = receive(peer, min(16384, budget))
            budget -= len(data)
            other = upstream if peer is core else core
            other.sendall(data)
            if budget == 0:
                return
