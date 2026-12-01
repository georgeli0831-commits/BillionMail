"""Closed HTTP operations; DNS validation and literal-address TLS dialing."""
import base64
import concurrent.futures
import ipaddress
import json
import re
import socket
import threading
from urllib.parse import urlsplit, parse_qsl
from public_dns import resolve_doh
from search_operations import validate_search
from auth_operations import validate_auth
from whatsapp_operations import validate_whatsapp
from mail_operations import validate_mail


class Refused(ValueError):
    pass


DNS_POOL = concurrent.futures.ThreadPoolExecutor(max_workers=4)
DNS_SLOTS = threading.BoundedSemaphore(4)
BAD_SUFFIXES = ('.localhost', '.local', '.internal', '.test', '.invalid')
DENIED_PREFIXES = tuple(ipaddress.ip_network(value) for value in (
    '0.0.0.0/8', '100.64.0.0/10', '192.0.0.0/24', '192.0.2.0/24',
    '192.31.196.0/24', '192.52.193.0/24', '192.175.48.0/24', '192.88.99.0/24',
    '198.18.0.0/15', '198.51.100.0/24', '203.0.113.0/24', '240.0.0.0/4',
    '168.63.129.16/32', '2001::/23', '2001:db8::/32', '2620:4f:8000::/48',
    '2002::/16', '3fff::/20'))


def resolve_public(host):
    if not DNS_SLOTS.acquire(blocking=False):
        raise Refused('DNS_BUSY')
    future = DNS_POOL.submit(socket.getaddrinfo, host, 443, 0, socket.SOCK_STREAM)
    future.add_done_callback(lambda unused: DNS_SLOTS.release())
    try:
        rows = future.result(timeout=3)
    except Exception:
        raise Refused('DNS_UNAVAILABLE') from None
    addresses = list(dict.fromkeys(row[4][0] for row in rows))
    # Some local TUN proxies return only synthetic mapping addresses. Resolve
    # the real public records over a fixed authenticated DNS channel instead
    # of relaxing the private-address policy or changing the user's proxy.
    fake_net = ipaddress.ip_network('198.18.0.0/15')
    if addresses and all(ipaddress.ip_address(value) in fake_net for value in addresses):
        try:
            addresses = resolve_doh(host)
        except (OSError, ValueError):
            raise Refused('DNS_UNAVAILABLE') from None
    if not addresses or len(addresses) > 32:
        raise Refused('DNS_REFUSED')
    for address in addresses:
        ip = ipaddress.ip_address(address)
        if not ip.is_global or ip.is_multicast or (isinstance(ip, ipaddress.IPv6Address) and (ip.ipv4_mapped is not None or ip not in ipaddress.ip_network('2000::/3'))) or any(ip.version == prefix.version and ip in prefix for prefix in DENIED_PREFIXES):
            raise Refused('NON_PUBLIC_ADDRESS')
    return addresses


def target(raw):
    if not isinstance(raw, str) or len(raw) > 8192 or any(c in raw for c in '\\\r\n\t\x00'):
        raise Refused('INVALID_URL')
    u = urlsplit(raw)
    try:
        if u.scheme != 'https' or u.port not in (None, 443) or u.username is not None or u.password is not None or u.fragment or not u.hostname:
            raise Refused('HTTPS_443_REQUIRED')
    except ValueError:
        raise Refused('INVALID_URL') from None
    host = u.hostname.lower()
    if not re.fullmatch(r'[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?', host) or '.' not in host or host.endswith(BAD_SUFFIXES) or '%' in host:
        raise Refused('INVALID_HOST')
    try:
        ipaddress.ip_address(host)
    except ValueError:
        pass
    else:
        raise Refused('HOSTNAME_REQUIRED')
    if any(not part or part.startswith('-') or part.endswith('-') for part in host.split('.')):
        raise Refused('INVALID_HOST')
    if u.path.startswith('//') or '%' in u.path or any(p in ('.', '..') for p in u.path.split('/')):
        raise Refused('INVALID_PATH')
    return u, host


def operation(data, catalog):
    if not isinstance(data, dict) or set(data) != {'purpose', 'method', 'url', 'headers', 'body'}:
        raise Refused('INVALID_OPERATION')
    purpose, method = data['purpose'], data['method']
    u, host = target(data['url'])
    if not isinstance(data['headers'], dict) or len(data['headers']) > 8:
        raise Refused('INVALID_HEADERS')
    headers = {}
    allowed = {'authorization', 'content-type', 'accept', 'anthropic-version', 'x-api-key', 'x-subscription-token', 'user-agent', 'idempotency-key'}
    for key, value in data['headers'].items():
        if not isinstance(key, str) or key.lower() not in allowed or not isinstance(value, str) or len(value) > 8192 or any(c in value for c in '\r\n\x00'):
            raise Refused('INVALID_HEADERS')
        headers[key.lower()] = value
    try:
        body = base64.b64decode(data['body'] or '', validate=True)
    except (ValueError, TypeError):
        raise Refused('INVALID_BODY') from None
    if len(body) > catalog['limits']['request_bytes']:
        raise Refused('BODY_LIMIT')
    if 'idempotency-key' in headers and purpose != 'mail':
        raise Refused('INVALID_HEADERS')
    protocol = 'openai'
    if purpose == 'ai':
        profile = catalog['ai'].get(host)
        if profile is None or u.query:
            raise Refused('AI_HOST_REFUSED')
        protocol = profile['protocol']
        suffix = next((u.path[len(p):] for p in profile['prefixes'] if u.path in (p + '/models', p + '/chat/completions')), None)
        if suffix == '/models' and method == 'GET' and not body:
            pass
        elif suffix == '/chat/completions' and method == 'POST':
            validate_chat(body, catalog['limits']['max_tokens'])
        else:
            raise Refused('AI_OPERATION_REFUSED')
        if not headers.get('authorization') and not headers.get('x-api-key'):
            raise Refused('AI_CREDENTIAL_REQUIRED')
        if headers.get('x-subscription-token'):
            raise Refused('AI_HEADERS_REFUSED')
    elif purpose == 'search':
        try:
            validate_search(u, host, method, headers, body, catalog)
        except ValueError:
            raise Refused('SEARCH_OPERATION_REFUSED') from None
    elif purpose == 'auth':
        try:
            validate_auth(u, host, method, headers, body)
        except ValueError:
            raise Refused('AUTH_OPERATION_REFUSED') from None
    elif purpose == 'whatsapp':
        try:
            validate_whatsapp(u, host, method, headers, body)
        except ValueError:
            raise Refused('WHATSAPP_OPERATION_REFUSED') from None
    elif purpose == 'mail':
        try:
            validate_mail(u, host, method, headers, body)
        except ValueError:
            raise Refused('MAIL_OPERATION_REFUSED') from None
    elif purpose == 'web':
        if method != 'GET' or body or any(k in headers for k in ('authorization', 'x-api-key', 'x-subscription-token')):
            raise Refused('WEB_OPERATION_REFUSED')
    else:
        raise Refused('PURPOSE_REFUSED')
    headers['accept-encoding'] = 'identity'
    headers['connection'] = 'close'
    return {'purpose': purpose, 'method': method, 'url': u, 'host': host, 'body': body, 'headers': headers, 'protocol': protocol}


def validate_chat(body, max_tokens):
    try:
        value = json.loads(body)
    except (ValueError, UnicodeError):
        raise Refused('CHAT_JSON_REQUIRED') from None
    if not isinstance(value, dict) or not isinstance(value.get('model'), str) or not 1 <= len(value['model']) <= 200:
        raise Refused('CHAT_MODEL_REQUIRED')
    if not isinstance(value.get('messages'), list) or not 1 <= len(value['messages']) <= 100:
        raise Refused('CHAT_MESSAGES_REQUIRED')
    if value.get('tools') or value.get('functions') or value.get('tool_choice') not in (None, 'none') or value.get('function_call') not in (None, 'none') or value.get('n', 1) != 1:
        raise Refused('TOOLS_DISABLED')
    tokens = value.get('max_tokens') or value.get('max_completion_tokens')
    if not isinstance(tokens, int) or isinstance(tokens, bool) or not 1 <= tokens <= max_tokens:
        raise Refused('TOKEN_LIMIT_REQUIRED')
    if 'stream' in value and not isinstance(value['stream'], bool):
        raise Refused('INVALID_STREAM')
    for message in value['messages']:
        if not isinstance(message, dict) or message.get('role') not in ('system', 'developer', 'user', 'assistant') or not isinstance(message.get('content'), str):
            raise Refused('TEXT_MESSAGES_ONLY')
    return value
