"""Closed WhatsApp Cloud API operation for the manual send path.

Exactly one request exists: POST https://graph.facebook.com/v26.0/<phone-number-id>/messages
with a single free-form text body to one recipient. No templates, media,
reads, account management or other Graph API calls. The pinned version must
match core's okwhip/whatsappcloud.GraphVersion. Okwhip modification, 2026-12-01.
"""
import json
import re

HOST = 'graph.facebook.com'
PATH = re.compile(r'/v26\.0/[0-9]{5,20}/messages')
TOKEN = re.compile(r'Bearer [A-Za-z0-9._-]{20,1000}')
FIELDS = {'messaging_product', 'recipient_type', 'to', 'type', 'text'}


def refuse():
    raise ValueError('WHATSAPP_OPERATION_REFUSED')


def _no_duplicates(pairs):
    keys = [k for k, _ in pairs]
    if len(keys) != len(set(keys)):
        refuse()
    return dict(pairs)


def validate_whatsapp(u, host, method, headers, body):
    if method != 'POST' or host != HOST or u.query or not PATH.fullmatch(u.path):
        refuse()
    if any(k in headers for k in ('x-api-key', 'x-subscription-token', 'anthropic-version')):
        refuse()
    if not TOKEN.fullmatch(headers.get('authorization', '')):
        refuse()
    if headers.get('content-type', '').split(';')[0].strip().lower() != 'application/json':
        refuse()
    if not body or len(body) > 32768:
        refuse()
    try:
        data = json.loads(body.decode('utf-8'), object_pairs_hook=_no_duplicates)
    except (UnicodeError, ValueError):
        refuse()
    if not isinstance(data, dict) or set(data) != FIELDS:
        refuse()
    if data['messaging_product'] != 'whatsapp' or data['recipient_type'] != 'individual' or data['type'] != 'text':
        refuse()
    if not isinstance(data['to'], str) or not re.fullmatch(r'[1-9][0-9]{6,14}', data['to']):
        refuse()
    text = data['text']
    if not isinstance(text, dict) or set(text) != {'preview_url', 'body'} or text['preview_url'] is not False:
        refuse()
    if not isinstance(text['body'], str) or not text['body'].strip() or len(text['body']) > 4096 or '\x00' in text['body']:
        refuse()
