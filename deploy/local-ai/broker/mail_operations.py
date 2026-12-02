"""Closed HTTPS email provider operation for console mail.

Exactly one request exists: POST https://api.resend.com/emails with a single
composed message (no attachments, cc, bcc, scheduling, tags or templates) and a
required Idempotency-Key. No domain, key, audience or webhook management.
Sender-domain authorization happens in core. Okwhip modification, 2026-12-01.
"""
import json
import re

HOST = 'api.resend.com'
TOKEN = re.compile(r'Bearer re_[A-Za-z0-9_]{16,200}')
IDEMPOTENCY = re.compile(r'[A-Za-z0-9_-]{8,128}')
ADDRESS = re.compile(r'[^\s@<>",;\x00-\x1f]{1,64}@[A-Za-z0-9.-]{1,253}')
FROM = re.compile(r'(?:[^<>\r\n\x00]{0,200} )?<' + ADDRESS.pattern + r'>|' + ADDRESS.pattern)
HEADER = re.compile(r'List-Unsubscribe|List-Unsubscribe-Post|List-Id|X-[A-Za-z0-9-]{1,60}')
REQUIRED = {'from', 'to', 'subject'}
OPTIONAL = {'html', 'text', 'reply_to', 'headers'}
MAX_BODY = 1 << 20
SEND_LIMIT_NAMES = {'rate_limit_exceeded', 'daily_quota_exceeded', 'monthly_quota_exceeded'}


def quota_response_headers(response):
    """The mail broker forwards proved counters only, without provider details."""
    headers = []
    for key in ('X-Resend-Daily-Quota', 'X-Resend-Monthly-Quota'):
        value = response.getheader(key, '')
        if re.fullmatch(r'[0-9]{1,9}', value):
            headers.append((key, value))
    return headers


def limit_response(response):
    """Pass only stable limit metadata, never the provider's raw error."""
    raw = response.read(4097)
    if len(raw) > 4096:
        return '', ()
    try:
        data = json.loads(raw, object_pairs_hook=_no_duplicates)
    except (UnicodeError, ValueError):
        return '', ()
    name = data.get('name') if isinstance(data, dict) else None
    if not isinstance(name, str) or name not in SEND_LIMIT_NAMES:
        return '', ()
    headers = []
    for key in ('Retry-After', 'Ratelimit-Reset'):
        value = response.getheader(key, '')
        if re.fullmatch(r'[0-9A-Za-z,: ]{1,64}', value):
            headers.append((key, value))
    return name, headers


def refuse():
    raise ValueError('MAIL_OPERATION_REFUSED')


def _no_duplicates(pairs):
    keys = [k for k, _ in pairs]
    if len(keys) != len(set(keys)):
        refuse()
    return dict(pairs)


def _clean(value, limit):
    return isinstance(value, str) and 0 < len(value) <= limit and not any(c in value for c in '\r\n\x00')


def validate_mail(u, host, method, headers, body):
    if method != 'POST' or host != HOST or u.query or u.path != '/emails':
        refuse()
    if any(k in headers for k in ('x-api-key', 'x-subscription-token', 'anthropic-version')):
        refuse()
    if not TOKEN.fullmatch(headers.get('authorization', '')):
        refuse()
    if not IDEMPOTENCY.fullmatch(headers.get('idempotency-key', '')):
        refuse()
    if headers.get('content-type', '').split(';')[0].strip().lower() != 'application/json':
        refuse()
    if not body or len(body) > MAX_BODY:
        refuse()
    try:
        data = json.loads(body.decode('utf-8'), object_pairs_hook=_no_duplicates)
    except (UnicodeError, ValueError):
        refuse()
    if not isinstance(data, dict) or not REQUIRED <= set(data) or not set(data) <= REQUIRED | OPTIONAL:
        refuse()
    if not _clean(data['from'], 320) or not FROM.fullmatch(data['from']):
        refuse()
    to = data['to']
    if not isinstance(to, list) or not 1 <= len(to) <= 50 or not all(_clean(v, 320) and ADDRESS.fullmatch(v) for v in to):
        refuse()
    if not _clean(data['subject'], 998) or not data['subject'].strip():
        refuse()
    html, text = data.get('html'), data.get('text')
    for value in (html, text):
        if value is not None and (not isinstance(value, str) or '\x00' in value):
            refuse()
    if not (isinstance(html, str) and html.strip()) and not (isinstance(text, str) and text.strip()):
        refuse()
    if 'reply_to' in data and not (_clean(data['reply_to'], 320) and ADDRESS.fullmatch(data['reply_to'])):
        refuse()
    if 'headers' in data:
        extra = data['headers']
        if not isinstance(extra, dict) or len(extra) > 20:
            refuse()
        for name, value in extra.items():
            if not HEADER.fullmatch(name) or not _clean(value, 2048):
                refuse()
