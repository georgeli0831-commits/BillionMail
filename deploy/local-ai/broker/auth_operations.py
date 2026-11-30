"""Closed sign-in operations for optional Google OIDC / Cloudflare Access.

Only three requests exist: Google's token exchange, Google's JWKS and an
Access team's JWKS. No userinfo, no refresh, no other Google or Cloudflare API.
Okwhip modification, 2026-11-30.
"""
import re
from urllib.parse import parse_qsl

TEAM = re.compile(r'[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com')
TOKEN_FIELDS = {'grant_type', 'code', 'client_id', 'client_secret', 'redirect_uri', 'code_verifier'}


def refuse():
    raise ValueError('AUTH_OPERATION_REFUSED')


def validate_auth(u, host, method, headers, body):
    if any(k in headers for k in ('authorization', 'x-api-key', 'x-subscription-token', 'anthropic-version')):
        refuse()
    if u.query and host != 'oauth2.googleapis.com':
        refuse()
    if method == 'GET':
        if body or u.query:
            refuse()
        if host == 'www.googleapis.com' and u.path == '/oauth2/v3/certs':
            return
        if TEAM.fullmatch(host) and u.path == '/cdn-cgi/access/certs':
            return
        refuse()
    if method != 'POST' or host != 'oauth2.googleapis.com' or u.path != '/token' or u.query:
        refuse()
    if headers.get('content-type', '').split(';')[0].strip().lower() != 'application/x-www-form-urlencoded':
        refuse()
    if not body or len(body) > 8192:
        refuse()
    try:
        pairs = parse_qsl(body.decode('ascii'), keep_blank_values=True, strict_parsing=True)
    except (UnicodeError, ValueError):
        refuse()
    fields = dict(pairs)
    if len(pairs) != len(fields) or set(fields) != TOKEN_FIELDS or fields['grant_type'] != 'authorization_code':
        refuse()
    if not all(fields[k] for k in TOKEN_FIELDS) or not re.fullmatch(r'[A-Za-z0-9_-]{43,128}', fields['code_verifier']):
        refuse()
    if not re.fullmatch(r'https://[^\s/?#]+/api/okwhip/auth/google/callback|http://(?:127\.0\.0\.1|localhost)(?::[0-9]{1,5})?/api/okwhip/auth/google/callback', fields['redirect_uri']):
        refuse()
