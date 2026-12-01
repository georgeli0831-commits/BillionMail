"""Synthetic WhatsApp Cloud API send policy tests. No DNS, sockets or accounts."""
import base64
import json
import unittest
from urllib.parse import urlsplit

import policy
from whatsapp_operations import validate_whatsapp

URL = 'https://graph.facebook.com/v26.0/123456789012345/messages'
HEADERS = {'authorization': 'Bearer ' + 'S' * 40, 'content-type': 'application/json'}
BODY = {'messaging_product': 'whatsapp', 'recipient_type': 'individual', 'to': '15551234567',
        'type': 'text', 'text': {'preview_url': False, 'body': 'Synthetic service reply'}}


def check(url=URL, method='POST', headers=None, body=None):
    u = urlsplit(url)
    raw = body if isinstance(body, bytes) else json.dumps(BODY if body is None else body).encode()
    return validate_whatsapp(u, u.hostname, method, HEADERS if headers is None else headers, raw)


class WhatsAppOperationsTests(unittest.TestCase):
    def test_single_text_send_allowed(self):
        self.assertIsNone(check())
        self.assertIsNone(check(body=dict(BODY, text={'preview_url': False, 'body': '你好' * 2000})))

    def test_other_hosts_paths_methods_versions_refused(self):
        for url, method in (('https://graph.facebook.com/v25.0/123456789012345/messages', 'POST'),
                            ('https://graph.facebook.com/v26.0/123456789012345/messages', 'GET'),
                            ('https://graph.facebook.com/v26.0/123456789012345/media', 'POST'),
                            ('https://graph.facebook.com/v26.0/123456789012345/message_templates', 'POST'),
                            ('https://graph.facebook.com/v26.0/me/messages', 'POST'),
                            ('https://graph.facebook.com/v26.0/123456789012345/messages?debug=all', 'POST'),
                            ('https://graph.facebook.com/v26.0/123456789012345/messages/x', 'POST'),
                            ('https://graph.facebook.com/v26.0/123456789012345', 'POST'),
                            ('https://evil.example.org/v26.0/123456789012345/messages', 'POST'),
                            ('https://graph.facebook.com.evil.org/v26.0/123456789012345/messages', 'POST'),
                            ('https://graph.instagram.com/v26.0/123456789012345/messages', 'POST')):
            with self.subTest(url=url, method=method), self.assertRaises(ValueError):
                check(url, method)

    def test_body_is_exactly_one_text_message(self):
        cases = [dict(BODY, type='template'), dict(BODY, type='image'), dict(BODY, to='+15551234567'),
                 dict(BODY, to='0123'), dict(BODY, to=['15551234567']), dict(BODY, recipient_type='group'),
                 dict(BODY, messaging_product='sms'), dict(BODY, text={'preview_url': True, 'body': 'x'}),
                 dict(BODY, text={'body': 'x'}), dict(BODY, text={'preview_url': False, 'body': ' '}),
                 dict(BODY, text={'preview_url': False, 'body': 'x' * 4097}), dict(BODY, context={'message_id': 'x'}),
                 dict(BODY, biz_opaque_callback_data='x'), {k: v for k, v in BODY.items() if k != 'to'}, ['x']]
        for body in cases:
            with self.subTest(body=body), self.assertRaises(ValueError):
                check(body=body)
        for raw in (b'', b'not json', b'{"to":"1","to":"2"}', json.dumps(BODY).encode() * 2, b'\xff'):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                check(body=raw)

    def test_headers_exact(self):
        for headers in ({'content-type': 'application/json'},
                        {'authorization': 'Basic abc', 'content-type': 'application/json'},
                        {'authorization': 'Bearer short', 'content-type': 'application/json'},
                        dict(HEADERS, **{'content-type': 'application/x-www-form-urlencoded'}),
                        dict(HEADERS, **{'x-api-key': 'synthetic'}),
                        dict(HEADERS, **{'x-subscription-token': 'synthetic'})):
            with self.subTest(headers=headers), self.assertRaises(ValueError):
                check(headers=headers)

    def test_policy_routes_purpose_and_other_purposes_cannot_reach_graph(self):
        catalog = {'limits': {'request_bytes': 2097152}, 'ai': {}, 'search': {'host': 'api.search.brave.com', 'path': '/res/v1/web/search'}}
        op = {'purpose': 'whatsapp', 'method': 'POST', 'url': URL, 'headers': dict(HEADERS),
              'body': base64.b64encode(json.dumps(BODY).encode()).decode()}
        self.assertEqual(policy.operation(op, catalog)['host'], 'graph.facebook.com')
        for purpose in ('web', 'auth', 'search', 'ai'):
            with self.subTest(purpose=purpose), self.assertRaises(policy.Refused):
                policy.operation(dict(op, purpose=purpose), catalog)
        with self.assertRaises(policy.Refused):
            policy.operation(dict(op, purpose='whatsapp', method='GET', body=''), catalog)


if __name__ == '__main__':
    unittest.main()
