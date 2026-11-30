"""Check the QA TLS fixture against unmodified production policy/upstream code."""
import base64
import json
from pathlib import Path
import tempfile
import unittest
from urllib.parse import urlsplit

import broker_fixture
import provider_fixture
from certificates import generate

import policy
import upstream


class FixtureProtocolTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory(prefix='billionmail-qa-fixture-')
        root = Path(cls.temp.name)
        certs = Path('/qa-certs')
        if not certs.is_dir():
            certs = root / 'certs'
            generate(certs)
        broker_fixture.CERTS = certs
        provider_fixture.REPORT = root / 'counts.json'
        cls.sink = provider_fixture.start(certs)
        cls.previous = upstream.resolve_public, upstream.PinnedHTTPS
        upstream.resolve_public = broker_fixture.resolve_fixture
        upstream.PinnedHTTPS = broker_fixture.FixtureHTTPS
        catalog = Path('/opt/billionmail/local-ai/providers.json')
        if not catalog.exists():
            catalog = Path(__file__).resolve().parents[2] / 'deploy/local-ai/providers.json'
        cls.catalog = json.loads(catalog.read_text())

    @classmethod
    def tearDownClass(cls):
        upstream.resolve_public, upstream.PinnedHTTPS = cls.previous
        cls.sink.shutdown();cls.sink.server_close();cls.temp.cleanup()

    def request(self, host, name, stream=None):
        prefix = '/compatible-mode/v1' if 'dashscope' in host else '/v1'
        body = b''
        method, suffix = 'GET', '/models'
        if stream is not None:
            method, suffix = 'POST', '/chat/completions'
            body = json.dumps({'model': 'qa-' + name, 'messages': [{'role': 'user', 'content': 'Synthetic'}], 'max_tokens': 256, 'stream': stream}).encode()
        op = policy.operation({'purpose': 'ai', 'method': method, 'url': 'https://' + host + prefix + suffix, 'headers': {'authorization': 'Bearer synthetic-key-' + name, 'content-type': 'application/json'}, 'body': base64.b64encode(body).decode()}, self.catalog)
        connection, response = upstream.open_response(op)
        try:
            self.assertEqual(response.status, 200)
            return b''.join(upstream.chunks(op, response))
        finally:
            response.close();connection.close()

    def test_models_four_auth_protocols(self):
        for host, name in provider_fixture.SUPPLIERS.items():
            with self.subTest(provider=name):
                self.assertEqual(json.loads(self.request(host, name))['data'][0]['id'], 'qa-' + name)

    def test_four_generations_native_anthropic_conversion(self):
        for host, name in provider_fixture.SUPPLIERS.items():
            with self.subTest(provider=name):
                data = json.loads(self.request(host, name, False))
                self.assertEqual(data['choices'][0]['message']['content'], 'Synthetic generation 中文')
                self.assertEqual(data['usage']['total_tokens'], 18)

    def test_native_anthropic_stream_conversion(self):
        raw = self.request('api.anthropic.com', 'claude', True)
        self.assertIn(b'data: [DONE]', raw)
        parts = [json.loads(line[6:]) for line in raw.splitlines() if line.startswith(b'data: {')]
        text = ''.join(choice.get('delta', {}).get('content', '') for part in parts for choice in part.get('choices', []))
        self.assertIn(provider_fixture.HTML, text)

    def test_fixture_dial_denies_undeclared_host(self):
        with self.assertRaises(policy.Refused):
            broker_fixture.resolve_fixture('undeclared.example.org')

    def test_four_additional_search_protocols_through_production_broker(self):
        requests = [
            ('serper', 'google.serper.dev', '/search', {'q': 'synthetic cream WhatsApp wa.me', 'num': 2, 'gl': 'us', 'hl': 'en'}),
            ('tavily', 'api.tavily.com', '/search', {'query': 'synthetic cream WhatsApp wa.me', 'max_results': 2, 'search_depth': 'basic', 'topic': 'general', 'auto_parameters': False, 'include_answer': False, 'include_raw_content': False, 'include_images': False}),
            ('exa', 'api.exa.ai', '/search', {'query': 'synthetic cream WhatsApp wa.me', 'type': 'auto', 'numResults': 2, 'contents': {'highlights': True}}),
            ('hunter', 'api.hunter.io', '/v2/domain-search?domain=qa-supplier.example.org&limit=4&provenance=found', None),
        ]
        for name, host, path, value in requests:
            with self.subTest(provider=name):
                key = 'synthetic-key-' + name
                headers = {'authorization': 'Bearer ' + key} if name in ('tavily', 'hunter') else {'x-api-key': key}
                if value is not None:
                    headers['content-type'] = 'application/json'
                op = policy.operation({'purpose': 'search', 'method': 'GET' if value is None else 'POST', 'url': 'https://' + host + path, 'headers': headers, 'body': '' if value is None else base64.b64encode(json.dumps(value).encode()).decode()}, self.catalog)
                connection, response = upstream.open_response(op)
                try:
                    self.assertEqual(response.status, 200)
                    parsed = json.loads(b''.join(upstream.chunks(op, response)))
                    self.assertTrue(parsed.get('data') or parsed.get('results') or parsed.get('organic'))
                finally:
                    response.close();connection.close()


if __name__ == '__main__':
    unittest.main()
