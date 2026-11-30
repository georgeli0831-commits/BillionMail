"""Synthetic protocols only; no provider credentials or network requests."""
import base64
import io
import json
from pathlib import Path
import tempfile
import socket
import threading
import time
import http.client
import unittest
from unittest.mock import patch

import anthropic
import policy
from server import secret
from cancellation import Cancellation
import upstream as upstream_module

CATALOG = json.loads((Path(__file__).parent.parent / 'providers.json').read_text())


def request(host='api.openai.com', path='/v1/chat/completions', body=None):
    value = body or {'model': 'synthetic-model', 'messages': [{'role': 'user', 'content': 'test'}], 'max_tokens': 16}
    return {'purpose': 'ai', 'method': 'POST', 'url': 'https://' + host + path,
            'headers': {'Authorization': 'Bearer synthetic-only'},
            'body': base64.b64encode(json.dumps(value).encode()).decode()}


class PolicyTests(unittest.TestCase):
    def test_four_provider_operations(self):
        for host, path in [('api.openai.com', '/v1/chat/completions'), ('api.deepseek.com', '/chat/completions'),
                           ('api.anthropic.com', '/v1/chat/completions'), ('dashscope-intl.aliyuncs.com', '/compatible-mode/v1/chat/completions')]:
            with self.subTest(host=host):
                self.assertEqual(policy.operation(request(host, path), CATALOG)['host'], host)

    def test_no_raw_tunnel_port_redirect_or_internal(self):
        for change in [{'method': 'CONNECT'}, {'url': 'https://api.openai.com:587/v1/chat/completions'},
                       {'url': 'https://127.0.0.1/v1/chat/completions'}, {'url': 'https://api.openai.com/v1/%2e%2e/chat/completions'},
                       {'url': 'https://other.example.org/v1/chat/completions'}, {'headers': {'Cookie': 'synthetic'}}]:
            value = request(); value.update(change)
            with self.subTest(change=change), self.assertRaises(policy.Refused):
                policy.operation(value, CATALOG)

    def test_paid_tool_loops_and_unbounded_generation_refused(self):
        for change in [{'tools': [{'type': 'function'}]}, {'max_tokens': 0}, {'max_tokens': 8193}, {'n': 2}]:
            value = {'model': 'synthetic', 'messages': [{'role': 'user', 'content': 'test'}], 'max_tokens': 16}
            value.update(change)
            with self.subTest(change=change), self.assertRaises(policy.Refused):
                policy.operation(request(body=value), CATALOG)

    def test_dns_validates_every_address(self):
        rows = [(2, 1, 6, '', ('8.8.8.8', 443)), (2, 1, 6, '', ('127.0.0.1', 443))]
        with patch('policy.socket.getaddrinfo', return_value=rows), self.assertRaises(policy.Refused):
            policy.resolve_public('synthetic.example.org')

    def test_search_and_public_get_have_separate_credentials(self):
        value = {'purpose': 'search', 'method': 'GET', 'url': 'https://api.search.brave.com/res/v1/web/search?q=synthetic&count=1',
                 'headers': {'X-Subscription-Token': 'synthetic-only'}, 'body': ''}
        self.assertEqual(policy.operation(value, CATALOG)['purpose'], 'search')
        value['purpose'] = 'web'
        with self.assertRaises(policy.Refused):
            policy.operation(value, CATALOG)

    def test_native_messages_request_and_completion(self):
        op = policy.operation(request('api.anthropic.com'), CATALOG)
        path, headers, raw = anthropic.prepare(op)
        self.assertEqual(path, '/v1/messages')
        self.assertIn('x-api-key', headers)
        self.assertNotIn('authorization', headers)
        self.assertEqual(json.loads(raw)['max_tokens'], 16)
        response = anthropic.completion(json.dumps({'id': 'synthetic', 'model': 'synthetic', 'content': [{'type': 'text', 'text': '你好'}],
                                                   'usage': {'input_tokens': 2, 'output_tokens': 3}}).encode())
        parsed = json.loads(response)
        self.assertEqual(parsed['choices'][0]['message']['content'], '你好')
        self.assertEqual(parsed['usage']['total_tokens'], 5)

    def test_native_sse_and_interruption(self):
        events = [{'type': 'message_start', 'message': {'id': 's', 'model': 'synthetic'}},
                  {'type': 'content_block_delta', 'delta': {'type': 'text_delta', 'text': '<h1>你好</h1>'}},
                  {'type': 'message_delta', 'delta': {'stop_reason': 'end_turn'}, 'usage': {'output_tokens': 4}},
                  {'type': 'message_stop'}]
        stream = io.BytesIO(b''.join(b'data: ' + json.dumps(v).encode() + b'\n\n' for v in events))
        result = b''.join(anthropic.stream_events(stream))
        self.assertIn('<h1>你好</h1>'.encode(), result)
        self.assertTrue(result.endswith(b'data: [DONE]\n\n'))
        partial = io.BytesIO(b'data: {"type":"message_start","message":{}}\n\n')
        self.assertIn(b'upstream_stream_error', b''.join(anthropic.stream_events(partial)))

    def test_private_token_rejects_symlink_and_wide_mode(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / 'token'; path.write_text('a' * 64); path.chmod(0o600)
            self.assertEqual(secret(str(path)), 'a' * 64)
            link = Path(temp) / 'link'; link.symlink_to(path)
            with self.assertRaises(ValueError): secret(str(link))
            path.chmod(0o644)
            with self.assertRaises(ValueError): secret(str(path))

    def test_native_heartbeat_stream_stops_on_cancel_and_deadline(self):
        for disconnect in (True, False):
            with self.subTest(disconnect=disconnect):
                browser, core = socket.socketpair()
                upstream, provider = socket.socketpair()
                for connection_socket in (browser, core, upstream, provider):
                    self.addCleanup(connection_socket.close)
                cancel = Cancellation(browser, timeout=0.25 if not disconnect else 2)
                class Connection:
                    sock = upstream
                    def close(self): self.sock.close()
                cancel.upstream = Connection()
                cancel.upstream_socket = upstream
                response = upstream.makefile('rb')
                self.addCleanup(response.close)
                stopped = threading.Event()
                def produce():
                    try:
                        while not stopped.wait(0.01):
                            provider.sendall(b'data: {"type":"ping"}\n\n')
                    except OSError:
                        pass
                def consume():
                    try:
                        list(anthropic.stream_events(response, cancel))
                    except (OSError, ValueError):
                        pass
                    finally:
                        stopped.set()
                producer = threading.Thread(target=produce, daemon=True)
                consumer = threading.Thread(target=consume, daemon=True)
                cancel.start(); producer.start(); consumer.start()
                if disconnect: core.close()
                self.assertTrue(stopped.wait(1.5), 'heartbeat-only stream ignored cancellation/deadline')
                self.assertTrue(cancel.cancelled.is_set())
                cancel.close(); response.close(); browser.close(); core.close(); provider.close()
                consumer.join(0.5); producer.join(0.5)

    def test_cancel_close_between_check_and_request_cannot_reconnect(self):
        class Socket:
            def sendall(self, value): sent.append(value)
            def close(self): pass
        class Connection(http.client.HTTPConnection):
            def __init__(self): super().__init__('api.openai.com'); self.connects = 0
            def connect(self): self.connects += 1; self.sock = Socket()
        class Cancel:
            upstream = None
            upstream_socket = None
            checks = 0
            def check(self):
                self.checks += 1
                if self.checks == 2:
                    # Model the watcher closing just after the check's decision.
                    self.upstream.close()
        connection, sent = Connection(), []
        op = policy.operation(request(), CATALOG)
        with patch('upstream.resolve_public', return_value=['8.8.8.8']), patch('upstream.PinnedHTTPS', return_value=connection):
            with self.assertRaises(http.client.NotConnected):
                upstream_module.open_response(op, Cancel())
        self.assertEqual(connection.connects, 1)
        self.assertEqual(sent, [])


if __name__ == '__main__':
    unittest.main()
