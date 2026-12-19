import io
import json
import unittest
from urllib.parse import urlsplit

from mail_operations import limit_response, quota_response_headers, validate_mail

KEY = 'Bearer re_' + 'A' * 24
GOOD = {'from': 'Sales <sales@example.com>', 'to': ['buyer@example.org'], 'subject': 'Hello', 'html': '<p>Hi</p>',
        'headers': {'List-Unsubscribe': '<https://example.com/u>', 'List-Unsubscribe-Post': 'List-Unsubscribe=One-Click'}}


def call(url='https://api.resend.com/emails', method='POST', headers=None, body=None):
    h = {'authorization': KEY, 'content-type': 'application/json', 'idempotency-key': 'bm-0123456789abcdef'}
    if headers is not None:
        h.update(headers)
        h = {k: v for k, v in h.items() if v is not None}
    u = urlsplit(url)
    raw = json.dumps(GOOD if body is None else body).encode() if not isinstance(body, bytes) else body
    validate_mail(u, u.hostname, method, h, raw)


class MailOperationTest(unittest.TestCase):
    def test_quota_metadata_accepts_only_bounded_decimal_counters(self):
        class ProviderHeaders:
            def __init__(self, daily, monthly):
                self.values = {'X-Resend-Daily-Quota': daily, 'X-Resend-Monthly-Quota': monthly}

            def getheader(self, key, default):
                return self.values.get(key, default)

        self.assertEqual(quota_response_headers(ProviderHeaders('80', '2800')),
                         [('X-Resend-Daily-Quota', '80'), ('X-Resend-Monthly-Quota', '2800')])
        for invalid in ('-1', '1, 2', '8\r\nX-Headers: value', '9999999999', 'x'):
            self.assertEqual(quota_response_headers(ProviderHeaders(invalid, '0')),
                             [('X-Resend-Monthly-Quota', '0')])

    def test_rate_limit_response_only_returns_allowed_metadata(self):
        class ProviderResponse(io.BytesIO):
            def getheader(self, key, default):
                return {'Retry-After': '120', 'Ratelimit-Reset': '0\r\nX-Injected: x'}.get(key, default)

        result = limit_response(ProviderResponse(
            b'{"name":"monthly_quota_exceeded","message":"sensitive value from provider"}'
        ))
        self.assertEqual(result, ('monthly_quota_exceeded', [('Retry-After', '120')]))
        for raw in (b'{"name":"concurrent_idempotent_requests"}',
                    b'{"name":"rate_limit_exceeded","name":"daily_quota_exceeded"}',
                    b'{"name":[]}', b'invalid', b'x' * 4097):
            self.assertEqual(limit_response(ProviderResponse(raw)), ('', ()))

    def test_exact_send_is_allowed(self):
        call()
        call(body={'from': 'sales@example.com', 'to': ['a@example.org'], 'subject': 's', 'text': 'plain'})

    def test_other_endpoints_methods_and_hosts_refused(self):
        for url in ('https://api.resend.com/emails/batch', 'https://api.resend.com/domains', 'https://api.resend.com/emails?x=1',
                    'https://evil.example/emails', 'https://api.resend.com/api-keys'):
            with self.assertRaises(ValueError, msg=url):
                call(url=url)
        with self.assertRaises(ValueError):
            call(method='GET', body=b'')

    def test_credentials_and_idempotency_required(self):
        for headers in ({'authorization': None}, {'authorization': 'Bearer sk-abc'}, {'idempotency-key': None},
                        {'idempotency-key': 'short'}, {'x-api-key': 'x'}, {'content-type': 'text/plain'}):
            with self.assertRaises(ValueError, msg=headers):
                call(headers=headers)

    def test_fields_are_closed(self):
        for extra in ({'attachments': []}, {'bcc': ['x@example.org']}, {'cc': ['x@example.org']}, {'scheduled_at': 'in 1 hour'},
                      {'tags': []}, {'headers': {'Bcc': 'x@example.org'}}, {'headers': {'X-Bad': 'a\r\nBcc: x'}},
                      {'to': []}, {'to': ['x@example.org'] * 51}, {'to': ['Name <x@example.org>']}, {'subject': ''},
                      {'subject': 'a\nb'}, {'html': '', 'text': None}, {'from': 'a@b.c\r\nBcc: x@y.z'}, {'reply_to': 'bad'}):
            body = dict(GOOD)
            body.update(extra)
            body = {k: v for k, v in body.items() if v is not None}
            with self.assertRaises(ValueError, msg=extra):
                call(body=body)

    def test_duplicate_keys_and_size_refused(self):
        with self.assertRaises(ValueError):
            call(body=b'{"from":"a@b.co","from":"c@d.co","to":["x@y.co"],"subject":"s","text":"t"}')
        big = dict(GOOD, html='x' * (1 << 20))
        with self.assertRaises(ValueError):
            call(body=big)


class MailPolicyDispatchTest(unittest.TestCase):
    def test_policy_routes_mail_and_keeps_idempotency_key_mail_only(self):
        import base64
        from pathlib import Path
        import policy
        catalog = json.loads((Path(__file__).parent.parent / 'providers.json').read_text())
        value = {'purpose': 'mail', 'method': 'POST', 'url': 'https://api.resend.com/emails',
                 'headers': {'Authorization': KEY, 'Content-Type': 'application/json', 'Idempotency-Key': 'bm-0123456789abcdef'},
                 'body': base64.b64encode(json.dumps(GOOD).encode()).decode()}
        op = policy.operation(value, catalog)
        self.assertEqual((op['purpose'], op['host'], op['headers']['idempotency-key']), ('mail', 'api.resend.com', 'bm-0123456789abcdef'))
        for purpose in ('ai', 'search', 'web', 'auth'):
            with self.assertRaises(policy.Refused, msg=purpose):
                policy.operation(dict(value, purpose=purpose), catalog)
        with self.assertRaises(policy.Refused):
            policy.operation(dict(value, url='https://api.openai.com/v1/chat/completions'), catalog)


if __name__ == '__main__':
    unittest.main()
