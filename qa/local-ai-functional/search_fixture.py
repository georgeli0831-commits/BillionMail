"""QA-only synthetic search protocols; no real subscription or customer data."""
import json
from urllib.parse import parse_qs

SEARCH_HOSTS = {'google.serper.dev': 'serper', 'api.tavily.com': 'tavily',
                'api.exa.ai': 'exa', 'api.hunter.io': 'hunter'}
DOMAIN = 'qa-supplier.example.org'
SOURCE = 'https://' + DOMAIN + '/contact'
EMAIL = 'sales@' + DOMAIN
DESCRIPTION = 'Synthetic cream distributor. Public text: ' + EMAIL + ' https://wa.me/12025550100?text=Synthetic%20message'


def auth(handler, name):
    bearer = name in ('tavily', 'hunter')
    expected = 'synthetic-key-' + name
    assert handler.headers.get('Authorization') == ('Bearer ' + expected if bearer else None)
    assert handler.headers.get('X-API-KEY') == (None if bearer else expected)
    assert not handler.headers.get('X-Subscription-Token')


def handle_get(handler, host, path, record):
    if host != 'api.hunter.io':
        return False
    auth(handler, 'hunter')
    assert path.path == '/v2/domain-search'
    assert parse_qs(path.query) == {'domain': [DOMAIN], 'limit': ['4'], 'provenance': ['found']}
    assert not int(handler.headers.get('Content-Length', '0'))
    source = [{'uri': 'http://' + DOMAIN + '/contact'}]
    emails = [
        {'value': EMAIL, 'provenance': 'found', 'sources': source, 'verification': {'status': 'valid'}},
        {'value': 'inferred@' + DOMAIN, 'provenance': 'inferred', 'sources': source, 'verification': {'status': 'valid'}},
        {'value': 'nosource@' + DOMAIN, 'provenance': 'found', 'sources': [], 'verification': {'status': 'valid'}},
        {'value': 'foreign@other.example.org', 'provenance': 'found', 'sources': source},
    ]
    record(host, 'search')
    handler.reply({'data': {'domain': DOMAIN, 'organization': 'Synthetic Cream Distributor', 'emails': emails}})
    return True


def handle_post(handler, host, record):
    name = SEARCH_HOSTS.get(host)
    if name not in ('serper', 'tavily', 'exa'):
        return False
    auth(handler, name)
    assert handler.path == '/search' and handler.headers.get_content_type() == 'application/json'
    value = json.loads(handler.rfile.read(int(handler.headers['Content-Length'])))
    query = value.get('q') if name == 'serper' else value.get('query')
    assert 'synthetic cream' in query and 'WhatsApp wa.me' in query
    if name == 'serper':
        # Based on the public integration contract, not a real-account claim.
        assert set(value) == {'q', 'num', 'gl', 'hl'} and value['num'] == 2 and value['gl'] == 'us' and value['hl'] == 'en'
        response = {'organic': [{'link': SOURCE, 'title': 'Synthetic Cream Distributor', 'snippet': DESCRIPTION}]}
    elif name == 'tavily':
        assert set(value) == {'query', 'max_results', 'search_depth', 'topic', 'auto_parameters', 'include_answer', 'include_raw_content', 'include_images'}
        assert value['max_results'] == 2 and value['search_depth'] == 'basic' and value['topic'] == 'general'
        assert all(value[key] is False for key in ('auto_parameters', 'include_answer', 'include_raw_content', 'include_images'))
        response = {'results': [{'url': SOURCE, 'title': 'Synthetic Cream Distributor', 'content': DESCRIPTION}]}
    else:
        assert set(value) == {'query', 'type', 'numResults', 'contents'}
        assert value['type'] == 'auto' and value['numResults'] == 2 and value['contents'] == {'highlights': True}
        response = {'results': [{'url': SOURCE, 'title': 'Synthetic Cream Distributor', 'highlights': [DESCRIPTION]}]}
    record(host, 'search')
    handler.reply(response)
    return True
