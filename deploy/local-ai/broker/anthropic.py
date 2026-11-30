"""Native Messages API adapter for the existing original OpenAI-format UI."""
import json
import time
from policy import Refused, validate_chat

VERSION = '2026-10-21'


def prepare(op):
    headers = op['headers'].copy()
    key = headers.pop('x-api-key', '')
    authorization = headers.pop('authorization', '')
    if not key and authorization.startswith('Bearer '):
        key = authorization[7:]
    if not key:
        raise Refused('AI_CREDENTIAL_REQUIRED')
    headers['x-api-key'] = key
    headers['anthropic-version'] = VERSION
    headers['content-type'] = 'application/json'
    if op['method'] == 'GET':
        return '/v1/models', headers, b''
    value = validate_chat(op['body'], 8192)
    system, messages = [], []
    for item in value['messages']:
        if item['role'] in ('system', 'developer'):
            system.append(item['content'])
        else:
            messages.append({'role': item['role'], 'content': item['content']})
    if not messages:
        raise Refused('USER_MESSAGE_REQUIRED')
    native = {'model': value['model'], 'max_tokens': value.get('max_tokens') or value.get('max_completion_tokens'),
              'messages': messages, 'stream': value.get('stream', False)}
    if system:
        native['system'] = '\n\n'.join(system)
    return '/v1/messages', headers, json.dumps(native, ensure_ascii=False).encode()


def usage(value):
    source = value or {}
    incoming, outgoing = source.get('input_tokens', 0), source.get('output_tokens', 0)
    return {'prompt_tokens': incoming, 'completion_tokens': outgoing, 'total_tokens': incoming + outgoing}


def completion(body):
    value = json.loads(body)
    if not isinstance(value.get('content'), list):
        raise Refused('INVALID_PROVIDER_RESPONSE')
    text = ''.join(part.get('text', '') for part in value['content'] if part.get('type') == 'text')
    return json.dumps({'id': value.get('id', 'local-native'), 'object': 'chat.completion', 'created': int(time.time()),
                       'model': value.get('model', ''), 'choices': [{'index': 0, 'message': {'role': 'assistant', 'content': text},
                       'finish_reason': 'length' if value.get('stop_reason') == 'max_tokens' else 'stop'}],
                       'usage': usage(value.get('usage'))}, ensure_ascii=False).encode()


def encoded(value):
    return b'data: ' + json.dumps(value, ensure_ascii=False, separators=(',', ':')).encode() + b'\n\n'


def stream_events(response, cancellation=None):
    event_lines, byte_count, started, stopped = [], 0, False, False
    model, message_id = '', 'local-native'
    token_usage = {}
    while True:
        if cancellation is not None:
            cancellation.check()
        line = response.readline(65537)
        byte_count += len(line)
        if len(line) > 65536 or byte_count > 8 << 20:
            raise Refused('STREAM_LIMIT')
        if not line:
            if not stopped:
                yield encoded({'error': {'message': 'Provider stream ended before completion', 'type': 'upstream_stream_error'}})
            return
        if line.strip():
            event_lines.append(line)
            if sum(map(len, event_lines)) > 1 << 20:
                raise Refused('STREAM_EVENT_LIMIT')
            continue
        raw = b'\n'.join(item[5:].lstrip() for item in event_lines if item.startswith(b'data:'))
        event_lines = []
        if not raw:
            continue
        value = json.loads(raw)
        kind = value.get('type')
        if kind == 'message_start':
            message = value.get('message', {})
            model, message_id = message.get('model', ''), message.get('id', message_id)
            token_usage.update(message.get('usage', {}))
            started = True
            yield encoded(chunk(message_id, model, {'role': 'assistant', 'content': ''}))
        elif kind == 'content_block_delta' and value.get('delta', {}).get('type') == 'text_delta':
            if not started:
                raise Refused('INVALID_STREAM_ORDER')
            yield encoded(chunk(message_id, model, {'content': value['delta'].get('text', '')}))
        elif kind == 'message_delta':
            token_usage.update(value.get('usage', {}))
            reason = value.get('delta', {}).get('stop_reason')
            if reason:
                final = chunk(message_id, model, {}, 'length' if reason == 'max_tokens' else 'stop')
                final['usage'] = usage(token_usage)
                yield encoded(final)
        elif kind == 'message_stop':
            stopped = True
            yield b'data: [DONE]\n\n'
            return
        elif kind == 'error':
            yield encoded({'error': {'message': 'Provider generation failed', 'type': 'upstream_error'}})
            return


def chunk(message_id, model, delta, finish=None):
    return {'id': message_id, 'object': 'chat.completion.chunk', 'created': int(time.time()), 'model': model,
            'choices': [{'index': 0, 'delta': delta, 'finish_reason': finish}]}
