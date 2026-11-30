"""Synthetic operation policy tests. No DNS, sockets or provider accounts."""
import copy
import json
from pathlib import Path
from urllib.parse import urlsplit
import unittest

from search_operations import validate_search

CATALOG = json.loads((Path(__file__).parent.parent / 'providers.json').read_text())


def operation(name):
    if name == 'brave':
        return ['https://api.search.brave.com/res/v1/web/search?q=synthetic&count=10', 'GET', {'x-subscription-token': 'synthetic-brave'}, b'']
    if name == 'hunter':
        return ['https://api.hunter.io/v2/domain-search?domain=example.org&limit=10&provenance=found', 'GET', {'authorization': 'Bearer synthetic-hunter'}, b'']
    if name == 'serper':
        return ['https://google.serper.dev/search', 'POST', {'x-api-key': 'synthetic-serper', 'content-type': 'application/json'}, {'q': 'synthetic cream email contact', 'num': 10, 'gl': 'us', 'hl': 'en'}]
    if name == 'tavily':
        return ['https://api.tavily.com/search', 'POST', {'authorization': 'Bearer synthetic-tavily', 'content-type': 'application/json'}, {'query': 'synthetic', 'max_results': 10, 'search_depth': 'basic', 'topic': 'general', 'auto_parameters': False, 'include_answer': False, 'include_raw_content': False, 'include_images': False}]
    return ['https://api.exa.ai/search', 'POST', {'x-api-key': 'synthetic-exa', 'content-type': 'application/json'}, {'query': 'synthetic', 'type': 'auto', 'numResults': 10, 'contents': {'highlights': True}}]


def validate(row):
    url, method, headers, body = row
    raw = json.dumps(body).encode() if isinstance(body, dict) else body
    parsed = urlsplit(url)
    return validate_search(parsed, parsed.hostname, method, headers, raw, CATALOG)


class SearchOperationsTests(unittest.TestCase):
    def test_five_exact_single_page_operations(self):
        for name in ('brave', 'serper', 'tavily', 'exa', 'hunter'):
            with self.subTest(name=name):
                self.assertIsNone(validate(operation(name)))

    def test_hunter_never_finder_verifier_key_url_or_extra_enrichment(self):
        for url in ('https://api.hunter.io/v2/email-finder?domain=example.org&limit=1',
                    'https://api.hunter.io/v2/email-verifier?email=synthetic@example.org',
                    'https://api.hunter.io/v2/domain-search?domain=example.org&limit=1&provenance=found&api_key=synthetic',
                    'https://api.hunter.io/v2/domain-search?domain=127.0.0.1&limit=1&provenance=found',
                    'https://api.hunter.io/v2/domain-search?domain=example.org&limit=11&provenance=found',
                    'https://api.hunter.io/v2/domain-search?domain=example.org&limit=1&limit=2&provenance=found',
                    'https://api.hunter.io/v2/domain-search?domain=example.org&limit=1&provenance=inferred'):
            row = operation('hunter');row[0] = url
            with self.subTest(url=url), self.assertRaises(ValueError):
                validate(row)

    def test_no_wrong_header_cross_provider_credentials_or_missing_auth(self):
        for name in ('brave', 'serper', 'tavily', 'exa', 'hunter'):
            original = operation(name)
            for headers in ({'content-type': 'application/json'}, {**original[2], 'x-subscription-token': 'extra', 'authorization': 'Bearer extra', 'x-api-key': 'extra'}):
                row = copy.deepcopy(original);row[2] = headers
                with self.subTest(name=name, headers=headers), self.assertRaises(ValueError):
                    validate(row)

    def test_no_additional_fields_paging_research_or_paid_enrichment(self):
        changes = {'serper': [('page', 2), ('num', 11), ('num', True)],
                   'tavily': [('search_depth', 'advanced'), ('include_answer', True), ('include_images', True), ('auto_parameters', True), ('max_results', 11)],
                   'exa': [('type', 'deep'), ('contents', {'text': True}), ('numResults', 11), ('contents', {'highlights': 1})]}
        for name, cases in changes.items():
            for key, value in cases:
                row = operation(name);row[3][key] = value
                with self.subTest(name=name, key=key, value=value), self.assertRaises(ValueError):
                    validate(row)

    def test_unknown_endpoint_method_url_query_and_batch_refused(self):
        for name in ('serper', 'tavily', 'exa'):
            for field, value in ((0, 'https://other.example.org/search'), (0, operation(name)[0] + '?api_key=synthetic'), (1, 'GET'), (3, b'[]'), (3, b'{"query":"a","query":"b"}')):
                row = operation(name);row[field] = value
                with self.subTest(name=name, field=field), self.assertRaises(ValueError):
                    validate(row)


if __name__ == '__main__':
    unittest.main()
