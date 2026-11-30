"""Only QA bootstrap: production broker/policy, local strictly verified TLS fixtures."""
import sys
from urllib.parse import parse_qs, urlsplit

sys.path.insert(0, '/qa')
import broker_fixture as fixture
from provider_fixture import Handler

original_get = Handler.do_GET


def checked_get(handler):
    if handler.headers.get('Host') == 'api.search.brave.com':
        path = urlsplit(handler.path)
        assert path.path == '/res/v1/web/search'
        assert parse_qs(path.query) == {
            'q': ['synthetic cream distributor WhatsApp wa.me'],
            'count': ['2'], 'offset': ['0'], 'country': ['US'],
            'search_lang': ['en'], 'result_filter': ['web'],
            'text_decorations': ['false'], 'spellcheck': ['false'],
            'safesearch': ['strict']}
    return original_get(handler)

if __name__ == '__main__':
    Handler.do_GET = checked_get
    server = fixture.start(fixture.CERTS)
    fixture.upstream.resolve_public = fixture.resolve_fixture
    fixture.upstream.PinnedHTTPS = fixture.FixtureHTTPS
    fixture.ui_proxy.CORE = ('172.29.251.12', 80)
    try:
        fixture.server.main()
    finally:
        server.shutdown()
