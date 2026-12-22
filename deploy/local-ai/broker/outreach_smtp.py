"""Authenticated fixed mail routes. The core verifies TLS end to end."""
import hmac
import ipaddress
import os
import re
import select
import socket
import threading
import time
from typing import NamedTuple

from policy import DENIED_PREFIXES, resolve_public


class Route(NamedTuple):
    path: str
    upgrade: str
    host: str
    port: int


GMAIL = Route('/v1/outreach-smtp', 'okwhip-smtp-v1', 'smtp.gmail.com', 587)
ALI_SMTP = Route('/v1/alimail-smtp', 'okwhip-alimail-smtp-v1', 'smtp.qiye.aliyun.com', 465)
ALI_IMAP = Route('/v1/alimail-imap', 'okwhip-alimail-imap-v1', 'imap.qiye.aliyun.com', 993)
ALI_SUBMIT = Route('/v1/alimail-submit', 'okwhip-alimail-submit-v1', ALI_SMTP.host, ALI_SMTP.port)
DIRECTMAIL = Route('/v1/directmail-submit', 'okwhip-directmail-submit-v1', 'smtpdm.aliyun.com', 465)
SKEW = 15
MAX_STREAM = 1 << 20
# One incremental poll can fetch 200 × (8 KiB headers + 32 KiB text).
# Allow framing, TLS and metadata only in the IMAP server-to-core direction.
MAX_IMAP_RESPONSE = 10 << 20


def signature(key, direction, proof, route=GMAIL):
    data = f'{route.upgrade}\n{route.host}:{route.port}\n{direction}\n{proof}'.encode('ascii')
    return hmac.digest(key.encode('ascii'), data, 'sha256').hex()


def reviewed_ipv4(name):
    raw = os.environ.get(name, '')
    items = raw.split(',')
    if not raw or len(raw) > 255 or len(items) > 16 or len(items) != len(set(items)):
        raise ValueError('reviewed AliMail IPv4 list required')
    for literal in items:
        ip = ipaddress.IPv4Address(literal)
        if (str(ip) != literal or not ip.is_global or ip.is_multicast or
                any(ip in network for network in DENIED_PREFIXES if network.version == 4)):
            raise ValueError('exact public AliMail IPv4 required')
    return frozenset(items)


def open_workspace(route=GMAIL, reviewed=None):
    # All answers are checked, including any address we don't use. Connect
    # by literal IP without a second resolver lookup or environment proxy.
    answers = resolve_public(route.host)
    selected = next((address for address in answers if reviewed is None or address in reviewed), None)
    if selected is None:
        raise ValueError('no approved mail address')
    ip = ipaddress.ip_address(selected)
    upstream = socket.socket(socket.AF_INET if ip.version == 4 else socket.AF_INET6, socket.SOCK_STREAM)
    try:
        upstream.settimeout(3)
        upstream.connect((str(ip), route.port))
        return upstream
    except Exception:
        upstream.close()
        raise


class Workspace:
    def __init__(self, key, *, alimail=False, verification_only=False, pinned_submission=False, directmail=False):
        if not re.fullmatch('[0-9a-f]{64}', key) or key == '0' * 64:
            raise ValueError('invalid SMTP broker key')
        if pinned_submission and (not alimail or verification_only):
            raise ValueError('pinned submission requires the dedicated AliMail profile')
        if directmail and not pinned_submission:
            raise ValueError('DirectMail requires a pinned submission profile')
        self.key = key
        pinned = verification_only or pinned_submission
        routes = [] if pinned else [GMAIL]
        if alimail:
            routes.extend((ALI_SMTP, ALI_IMAP))
            if not verification_only:
                routes.append(ALI_SUBMIT)
        if directmail:
            routes.append(DIRECTMAIL)
        self.routes = {route.path: route for route in routes}
        self.pins = None
        if pinned:
            self.pins = {ALI_SMTP: reviewed_ipv4('ALIMAIL_SMTP_IPV4'), ALI_IMAP: reviewed_ipv4('ALIMAIL_IMAP_IPV4')}
            if pinned_submission:
                self.pins[ALI_SUBMIT] = self.pins[ALI_SMTP]
            if directmail:
                self.pins[DIRECTMAIL] = reviewed_ipv4('DIRECTMAIL_SMTP_IPV4')
                if self.pins[DIRECTMAIL] & self.pins[ALI_SMTP]:
                    raise ValueError('DirectMail and AliMail must have separate SMTP pins')
        self.lock = threading.Lock()
        self.used = {}
        self.slots = threading.BoundedSemaphore(2)

    def authenticate(self, headers, route):
        # Reject duplicate headers, chunked bodies, extra fields and targets.
        expected = {'host': 'okwhip-broker', 'connection': 'Upgrade',
                    'upgrade': route.upgrade, 'content-length': '0'}
        if len(headers) != len(expected) + 1 or any(headers.get(k) != v for k, v in expected.items()):
            return None
        match = re.fullmatch(r'HMAC ([0-9]{10})\.([0-9a-f]{48})\.([0-9a-f]{64})', headers.get('Authorization', ''))
        if not match:
            return None
        stamp, nonce, supplied = match.groups()
        proof = stamp + '.' + nonce
        now = int(time.time())
        if abs(now - int(stamp)) > SKEW or not hmac.compare_digest(signature(self.key, 'open', proof, route), supplied):
            return None
        with self.lock:
            self.used = {key: expiry for key, expiry in self.used.items() if expiry >= now}
            if nonce in self.used or len(self.used) >= 256:
                return None
            self.used[nonce] = int(stamp) + SKEW
        return signature(self.key, 'ready', proof, route)

    def handle(self, handler):
        handler.close_connection = True
        route = self.routes.get(handler.path)
        if (not route or handler.peer() not in handler.server.core_ips or
                handler.requestline != f'POST {route.path} HTTP/1.1'):
            return handler.reply(403, 'OPERATION_REFUSED')
        proof = self.authenticate(handler.headers, route)
        if not proof:
            return handler.reply(403, 'AUTHENTICATION_REQUIRED')
        if not self.slots.acquire(blocking=False):
            return handler.reply(429, 'LOCAL_CONCURRENCY_LIMIT')
        upgraded = False
        try:
            with open_workspace(route, self.pins[route] if self.pins is not None else None) as upstream:
                upgraded = True
                handler.connection.sendall((
                    'HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\n'
                    f'Upgrade: {route.upgrade}\r\nX-OKWhip-Proof: {proof}\r\n\r\n').encode('ascii'))
                relay(handler.connection, upstream, route=route)
        except (OSError, ValueError):
            if not upgraded:
                handler.reply(502, 'PROVIDER_UNAVAILABLE')
        finally:
            self.slots.release()


def configured(secret, primary_token, *, verification_only=False, pinned_submission=False):
    alimail = os.environ.get('BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED') == 'true'
    broker = os.environ.get('BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED') == 'true'
    dm = os.environ.get('BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED', 'false')
    if (dm not in ('false', 'true') or (dm == 'true' and not pinned_submission) or
            (dm != 'true' and os.environ.get('DIRECTMAIL_SMTP_IPV4'))):
        raise ValueError('invalid DirectMail broker configuration')
    if pinned_submission and (not alimail or not broker or os.environ.get('BILLIONMAIL_OKWHIP_AMANDA_ENABLED') != 'true'):
        raise ValueError('explicit Amanda broker opt-in required')
    if not broker or (verification_only and not alimail):
        return None
    key = secret(os.environ.get('BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE'))
    if hmac.compare_digest(key, primary_token):
        raise ValueError('dedicated SMTP broker key required')
    return Workspace(key, alimail=alimail, verification_only=verification_only,
                     pinned_submission=pinned_submission, directmail=dm == 'true')


def relay(core, upstream, *, route):
    # Only Gmail needs a plaintext greeting and the EHLO/STARTTLS exchange.
    # AliMail starts with a TLS ClientHello in both directions of mail flow.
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

    if route == GMAIL:
        reply(b'220')
        for expected, code in ((b'EHLO okwhiptrade.com\r\n', b'250'), (b'STARTTLS\r\n', b'220')):
            if line(core) != expected:
                raise ValueError('SMTP_COMMAND_REFUSED')
            upstream.sendall(expected)
            reply(code)

    # Only a TLS handshake may follow the upgrade. The broker never sees
    # the app password or plaintext message and never terminates mail TLS.
    header = bytearray()
    while len(header) < 5:
        header.extend(receive(core, 5 - len(header)))
    if header[:3] not in (b'\x16\x03\x01', b'\x16\x03\x03') or not 0 < int.from_bytes(header[3:], 'big') <= 16384:
        raise ValueError('TLS_REQUIRED')
    upstream.sendall(header)
    budget = MAX_STREAM
    response = MAX_IMAP_RESPONSE if route == ALI_IMAP else 0
    while budget > 0:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return
        ready, _, _ = select.select([core, upstream], [], [], min(10, remaining))
        if not ready:
            return
        for peer in ready:
            imap_response = peer is upstream and route == ALI_IMAP
            data = receive(peer, min(16384, response if imap_response else budget))
            if imap_response:
                response -= len(data)
            else:
                budget -= len(data)
            other = upstream if peer is core else core
            other.sendall(data)
            if budget == 0 or (imap_response and response == 0):
                return
