"""Credential-free fixed Cloudflare DoH; callers still validate every returned IP."""
import http.client
import ipaddress
import json
import re
import socket
import ssl
import threading
import time
from urllib.parse import urlencode

DNS_HOST = 'cloudflare-dns.com'
DNS_IP = '1.1.1.1'
MAX_BYTES = 64 << 10
TOTAL_SECONDS = 3


def _name(value):
    if not isinstance(value, str) or not 1 <= len(value) <= 254:
        raise ValueError('DNS_NAME_INVALID')
    name = value[:-1] if value.endswith('.') else value
    name = name.lower()
    if len(name) > 253 or '.' not in name or any(not re.fullmatch(r'[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?', part) for part in name.split('.')):
        raise ValueError('DNS_NAME_INVALID')
    try:
        ipaddress.ip_address(name)
    except ValueError:
        return name
    raise ValueError('DNS_NAME_INVALID')


class _Deadline:
    def __init__(self):
        self.end = time.monotonic() + TOTAL_SECONDS
        self.lock = threading.Lock()
        self.socket = None
        self.expired = False
        self.timer = threading.Timer(TOTAL_SECONDS, self.expire)
        self.timer.daemon = True
        self.timer.start()

    def remaining(self):
        value = self.end - time.monotonic()
        if self.expired or value <= 0:
            raise TimeoutError('DNS_DEADLINE')
        return value

    def attach(self, connection_socket):
        with self.lock:
            if self.expired:
                connection_socket.close()
                raise TimeoutError('DNS_DEADLINE')
            self.socket = connection_socket

    def detach(self, connection_socket):
        with self.lock:
            if self.socket is connection_socket:
                self.socket = None

    def expire(self):
        with self.lock:
            self.expired = True
            if self.socket is not None:
                try:
                    self.socket.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass

    def close(self):
        self.timer.cancel()


class _PinnedDoH(http.client.HTTPSConnection):
    def __init__(self, deadline):
        context = ssl.create_default_context()
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        super().__init__(DNS_HOST, 443, timeout=deadline.remaining(), context=context)
        self.deadline = deadline

    def connect(self):
        # A literal IPv4 socket avoids system DNS and environment proxy settings.
        raw = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.sock = raw
        self.deadline.attach(raw)
        try:
            raw.settimeout(self.deadline.remaining())
            raw.connect((DNS_IP, 443))
            wrapped = self._context.wrap_socket(raw, server_hostname=DNS_HOST, do_handshake_on_connect=False)
            self.sock = wrapped
            self.deadline.attach(wrapped)
            wrapped.settimeout(self.deadline.remaining())
            wrapped.do_handshake()
        except Exception:
            self.close()
            raise

def _unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('DNS_DUPLICATE_JSON_KEY')
        result[key] = value
    return result


def _answers(raw, host, kind):
    try:
        data = json.loads(raw.decode('utf-8'), object_pairs_hook=_unique,
                          parse_constant=lambda unused: (_ for _ in ()).throw(ValueError('DNS_JSON_INVALID')))
    except (UnicodeError, RecursionError) as error:
        raise ValueError('DNS_JSON_INVALID') from error
    if not isinstance(data, dict) or type(data.get('Status')) is not int or data['Status'] != 0:
        raise ValueError('DNS_STATUS_INVALID')
    for key in ('TC', 'RD', 'RA', 'AD', 'CD'):
        if key in data and type(data[key]) is not bool:
            raise ValueError('DNS_FLAGS_INVALID')
    if data.get('TC'):
        raise ValueError('DNS_TRUNCATED')
    question = data.get('Question')
    if not isinstance(question, list) or len(question) != 1 or not isinstance(question[0], dict) or set(question[0]) != {'name', 'type'}:
        raise ValueError('DNS_QUESTION_INVALID')
    if _name(question[0]['name']) != host or type(question[0]['type']) is not int or question[0]['type'] != kind:
        raise ValueError('DNS_QUESTION_MISMATCH')
    records = data.get('Answer', [])
    if not isinstance(records, list) or len(records) > 32:
        raise ValueError('DNS_ANSWER_INVALID')
    aliases, addresses = {}, []
    for row in records:
        if not isinstance(row, dict) or set(row) != {'name', 'type', 'TTL', 'data'}:
            raise ValueError('DNS_ANSWER_INVALID')
        name = _name(row['name'])
        if type(row['type']) is not int or type(row['TTL']) is not int or not 0 <= row['TTL'] <= 2147483647 or not isinstance(row['data'], str):
            raise ValueError('DNS_RECORD_INVALID')
        if row['type'] == 5:
            target = _name(row['data'])
            if name in aliases and aliases[name] != target:
                raise ValueError('DNS_CNAME_CONFLICT')
            aliases[name] = target
        elif row['type'] == kind:
            if '%' in row['data']:
                raise ValueError('DNS_ADDRESS_INVALID')
            address = ipaddress.ip_address(row['data'])
            if address.version != (4 if kind == 1 else 6):
                raise ValueError('DNS_ADDRESS_TYPE_MISMATCH')
            addresses.append((name, str(address)))
        else:
            raise ValueError('DNS_RECORD_TYPE_INVALID')
    reachable, current = {host}, host
    for _ in range(16):
        if current not in aliases:
            break
        current = aliases[current]
        if current in reachable:
            raise ValueError('DNS_CNAME_LOOP')
        reachable.add(current)
    else:
        raise ValueError('DNS_CNAME_LIMIT')
    if not set(aliases).issubset(reachable) or any(name not in reachable or name in aliases for name, unused in addresses):
        raise ValueError('DNS_UNRELATED_ANSWER')
    return [address for unused, address in addresses]


def _query(host, kind, deadline):
    connection = _PinnedDoH(deadline)
    response = None
    transport = None
    try:
        connection.connect()
        transport = connection.sock
        connection.auto_open = 0
        transport.settimeout(deadline.remaining())
        connection.request('GET', '/dns-query?' + urlencode({'name': host, 'type': 'A' if kind == 1 else 'AAAA'}),
                           headers={'Host': DNS_HOST, 'Accept': 'application/dns-json', 'Connection': 'close'})
        transport.settimeout(deadline.remaining())
        response = connection.getresponse()
        if response.status != 200 or response.getheader('Content-Type', '').split(';')[0].strip().lower() != 'application/dns-json':
            raise ValueError('DNS_HTTP_INVALID')
        if response.getheader('Content-Encoding', '').lower() not in ('', 'identity'):
            raise ValueError('DNS_ENCODING_INVALID')
        length = response.getheader('Content-Length')
        if length is not None and (not length.isdecimal() or int(length) > MAX_BYTES):
            raise ValueError('DNS_RESPONSE_LIMIT')
        parts, size = [], 0
        while True:
            # HTTPResponse.read1 closes its file at the exact Content-Length.
            # With Connection: close that can release the last socket reference;
            # never change the timeout of that already-consumed/closed socket.
            if response.isclosed() or (length is not None and size == int(length)):
                break
            transport.settimeout(deadline.remaining())
            part = response.read1(min(8192, MAX_BYTES + 1 - size))
            if not part:
                break
            size += len(part)
            if size > MAX_BYTES:
                raise ValueError('DNS_RESPONSE_LIMIT')
            parts.append(part)
        deadline.remaining()
        if length is not None and int(length) != size:
            raise ValueError('DNS_RESPONSE_TRUNCATED')
        return _answers(b''.join(parts), host, kind)
    finally:
        if response is not None:
            response.close()
        deadline.detach(transport)
        connection.close()


def resolve_doh(host):
    host = _name(host)
    deadline = _Deadline()
    try:
        # Do not return a usable A result until the AAAA response is also checked.
        addresses = _query(host, 1, deadline) + _query(host, 28, deadline)
        deadline.remaining()
        addresses = list(dict.fromkeys(addresses))
        if not addresses or len(addresses) > 32:
            raise ValueError('DNS_EMPTY_OR_TOO_MANY')
        return addresses
    except http.client.HTTPException as error:
        raise OSError('DNS_HTTP_FAILED') from error
    finally:
        deadline.close()
