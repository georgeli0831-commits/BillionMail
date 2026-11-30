"""Closed, single-request search operations. No fallback, enrichment or verifier."""
import ipaddress
import json
import re
from urllib.parse import parse_qsl


def refuse():
    raise ValueError('SEARCH_OPERATION_REFUSED')


def integer(value, minimum, maximum):
    return type(value) is int and minimum <= value <= maximum


def text_query(value):
    return isinstance(value, str) and 1 <= len(value) <= 600 and bool(value.strip()) and len(value.split()) <= 75 and not any(c in value for c in '\r\n\x00')


def domain(value):
    if not isinstance(value, str) or len(value) > 253 or not re.fullmatch(r'[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+', value):
        return False
    if value.endswith(('.local', '.localhost', '.internal')):
        return False
    try:
        ipaddress.ip_address(value)
    except ValueError:
        return True
    return False


def credential(headers, selected):
    for key in ('authorization', 'x-api-key', 'x-subscription-token'):
        value = headers.get(key)
        if key != selected and value:
            refuse()
    value = headers.get(selected)
    if not isinstance(value, str) or not value or len(value) > 8192 or any(c in value for c in '\r\n\x00'):
        refuse()
    if selected == 'authorization' and (not value.startswith('Bearer ') or not value[7:].strip()):
        refuse()


def json_object(body):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                refuse()
            result[key] = value
        return result
    try:
        value = json.loads(body, object_pairs_hook=unique)
    except (ValueError, UnicodeError, RecursionError):
        refuse()
    if not isinstance(value, dict):
        refuse()
    return value


def brave(u, method, headers, body, catalog):
    if u.hostname != catalog['search']['host'] or u.path != catalog['search']['path'] or method != 'GET' or body:
        refuse()
    credential(headers, 'x-subscription-token')
    pairs = parse_qsl(u.query, keep_blank_values=True)
    allowed = {'q', 'count', 'offset', 'country', 'search_lang', 'ui_lang', 'freshness', 'result_filter', 'text_decorations', 'spellcheck', 'safesearch'}
    if len(pairs) > 14 or len({k for k, unused in pairs}) != len(pairs) or any(k not in allowed for k, unused in pairs):
        refuse()
    query = dict(pairs)
    if not text_query(query.get('q')):
        refuse()
    for key, maximum in (('count', 20), ('offset', 9)):
        if key in query and (not re.fullmatch(r'[0-9]{1,2}', query[key]) or not (0 if key == 'offset' else 1) <= int(query[key]) <= maximum):
            refuse()


def validate_search(u, host, method, headers, body, catalog):
    """Inputs have passed policy.target/header/body bounds; raise ValueError only."""
    if host == catalog['search']['host']:
        return brave(u, method, headers, body, catalog)
    if host == 'api.hunter.io':
        if u.path != '/v2/domain-search' or method != 'GET' or body:
            refuse()
        credential(headers, 'authorization')
        pairs = parse_qsl(u.query, keep_blank_values=True)
        query = dict(pairs)
        if len(pairs) != len(query) or set(query) != {'domain', 'limit', 'provenance'} or query.get('provenance') != 'found' or not domain(query.get('domain')) or not re.fullmatch(r'[0-9]{1,2}', query.get('limit', '')) or not 1 <= int(query['limit']) <= 10:
            refuse()
        return
    if host not in ('google.serper.dev', 'api.tavily.com', 'api.exa.ai') or u.path != '/search' or method != 'POST' or u.query:
        refuse()
    if headers.get('content-type', '').split(';')[0].strip().lower() != 'application/json':
        refuse()
    credential(headers, 'authorization' if host == 'api.tavily.com' else 'x-api-key')
    value = json_object(body)
    if host == 'google.serper.dev':
        if not {'q', 'num'}.issubset(value) or set(value) - {'q', 'num', 'gl', 'hl'} or not text_query(value['q']) or not integer(value['num'], 1, 10):
            refuse()
        if 'gl' in value and (not isinstance(value['gl'], str) or not re.fullmatch('[a-z]{2}', value['gl'])):
            refuse()
        if 'hl' in value and (not isinstance(value['hl'], str) or not re.fullmatch('[a-z]{2,3}(?:-[a-z]{2,4})?', value['hl'])):
            refuse()
    elif host == 'api.tavily.com':
        expected = {'query', 'max_results', 'search_depth', 'topic', 'auto_parameters', 'include_answer', 'include_raw_content', 'include_images'}
        if set(value) != expected or not text_query(value['query']) or not integer(value['max_results'], 1, 10) or value['search_depth'] != 'basic' or value['topic'] != 'general':
            refuse()
        if any(value[key] is not False for key in ('auto_parameters', 'include_answer', 'include_raw_content', 'include_images')):
            refuse()
    else:
        if set(value) != {'query', 'type', 'numResults', 'contents'} or not text_query(value['query']) or value['type'] != 'auto' or not integer(value['numResults'], 1, 10) or value['contents'] != {'highlights': True}:
            refuse()
        if value['contents']['highlights'] is not True:
            refuse()
