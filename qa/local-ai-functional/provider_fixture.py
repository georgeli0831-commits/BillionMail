"""QA only: synthetic HTTPS provider protocols; never contacts a public host."""
import json
import ssl
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit, parse_qs
from search_fixture import handle_get, handle_post

MODELS = {'api.openai.com': 'qa-openai', 'api.deepseek.com': 'qa-deepseek',
          'dashscope.aliyuncs.com': 'qa-qwen', 'api.anthropic.com': 'qa-claude'}
SUPPLIERS = dict(zip(MODELS, ('openai', 'deepseek', 'qwen', 'claude')))
HTML = '<!DOCTYPE html><html><body><h1>Synthetic QA email 中文</h1><p>For fixture review only.</p></body></html>'
COUNTS = {}
LOCK = threading.Lock()
REPORT = Path('/tmp/qa-provider-evidence.json')


def record(host, kind):
    with LOCK:
        key = host + ':' + kind
        COUNTS[key] = COUNTS.get(key, 0) + 1
        REPORT.write_text(json.dumps(COUNTS, sort_keys=True))


class Handler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def log_message(self, *args):
        pass

    def reply(self, value, status=200):
        raw = json.dumps(value, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def authenticated(self, host):
        name = SUPPLIERS.get(host)
        if not name:
            return False
        expected = 'synthetic-key-' + name
        if host == 'api.anthropic.com':
            return self.headers.get('x-api-key') == expected and bool(self.headers.get('anthropic-version')) and not self.headers.get('Authorization')
        return self.headers.get('Authorization') == 'Bearer ' + expected

    def do_GET(self):
        host = self.headers.get('Host', '').split(':')[0]
        path = urlsplit(self.path)
        if handle_get(self, host, path, record):
            return
        if host in MODELS and path.path.endswith('/models'):
            if not self.authenticated(host):
                record(host, 'auth_rejected');return self.reply({'error': 'synthetic auth rejected'}, 401)
            record(host, 'models')
            return self.reply({'object': 'list', 'data': [{'id': MODELS[host], 'object': 'model', 'type': 'model', 'display_name': MODELS[host], 'created_at': '2026-01-01T00:00:00Z'}]})
        if host == 'api.search.brave.com' and path.path == '/res/v1/web/search':
            query = parse_qs(path.query)
            if self.headers.get('X-Subscription-Token') != 'synthetic-key-brave' or not query.get('q'):
                return self.reply({'error': 'synthetic auth rejected'}, 401)
            record(host, 'search')
            return self.reply({'web': {'results': [{'url': 'https://qa-supplier.example.org/about', 'title': 'Synthetic Cream Distributor', 'description': 'Synthetic cream dispenser wholesale buyer in US'}]}, 'query': {'altered': ''}, 'mixed': {'main': []}})
        if host == 'qa-supplier.example.org':
            record(host, 'web')
            raw = b'<html><body>Synthetic Cream Distributor. Cream dispensers wholesale. California, US.</body></html>'
            self.send_response(200);self.send_header('Content-Type', 'text/html');self.send_header('Content-Length', str(len(raw)));self.end_headers();self.wfile.write(raw);return
        return self.reply({'error': 'fixture route unavailable'}, 404)

    def do_POST(self):
        host = self.headers.get('Host', '').split(':')[0]
        if handle_post(self, host, record):
            return
        if host not in MODELS or not self.authenticated(host):
            record(host, 'auth_rejected');return self.reply({'error': 'synthetic auth rejected'}, 401)
        body = json.loads(self.rfile.read(int(self.headers.get('Content-Length', '0'))))
        native = host == 'api.anthropic.com'
        assert self.path == ('/v1/messages' if native else ('/compatible-mode/v1/chat/completions' if 'dashscope' in host else '/v1/chat/completions'))
        if body.get('model') == 'qa-error':
            record(host, 'intentional_error');return self.reply({'error': {'message': 'synthetic-key-' + SUPPLIERS[host]}}, 401)
        assert body.get('model') == MODELS[host]
        assert 1 <= (body.get('max_tokens') or body.get('max_completion_tokens')) <= 8192
        assert not body.get('tools') and not body.get('functions')
        stream = body.get('stream', False)
        record(host, 'native_stream' if native and stream else 'stream' if stream else 'native_generate' if native else 'generate')
        if not stream:
            if native:
                return self.reply({'id': 'qa-msg', 'type': 'message', 'role': 'assistant', 'model': MODELS[host], 'content': [{'type': 'text', 'text': 'Synthetic generation 中文'}], 'stop_reason': 'end_turn', 'usage': {'input_tokens': 11, 'output_tokens': 7}})
            return self.reply({'id': 'qa-chat', 'object': 'chat.completion', 'created': 1, 'model': MODELS[host], 'choices': [{'index': 0, 'message': {'role': 'assistant', 'content': 'Synthetic generation 中文'}, 'finish_reason': 'stop'}], 'usage': {'prompt_tokens': 11, 'completion_tokens': 7, 'total_tokens': 18}})
        self.send_response(200);self.send_header('Content-Type', 'text/event-stream');self.send_header('Connection', 'close');self.end_headers()
        if native:
            events = [('message_start', {'message': {'id': 'qa-msg', 'model': MODELS[host], 'usage': {'input_tokens': 11, 'output_tokens': 0}}})]
            events += [('content_block_delta', {'delta': {'type': 'text_delta', 'text': part}}) for part in ('```', HTML, '```')]
            events += [('message_delta', {'delta': {'stop_reason': 'end_turn'}, 'usage': {'output_tokens': 12}}), ('message_stop', {})]
            for event, data in events:
                data['type'] = event
                self.wfile.write(('event: ' + event + '\ndata: ' + json.dumps(data) + '\n\n').encode());self.wfile.flush()
        else:
            for part in ('```', HTML, '```'):
                data = {'id': 'qa-chat', 'object': 'chat.completion.chunk', 'created': 1, 'model': MODELS[host], 'choices': [{'index': 0, 'delta': {'content': part}, 'finish_reason': None}]}
                self.wfile.write(('data: ' + json.dumps(data) + '\n\n').encode());self.wfile.flush()
            data = {'id': 'qa-chat', 'choices': [{'index': 0, 'delta': {}, 'finish_reason': 'stop'}], 'usage': {'prompt_tokens': 11, 'completion_tokens': 12, 'total_tokens': 23}}
            self.wfile.write(('data: ' + json.dumps(data) + '\n\ndata: [DONE]\n\n').encode());self.wfile.flush()
        self.close_connection = True


def start(cert_dir):
    REPORT.write_text('{}')
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_cert_chain(str(cert_dir / 'provider.pem'), str(cert_dir / 'provider.key'))
    server = ThreadingHTTPServer(('127.0.0.1', 9443), Handler)
    server.socket = context.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server
