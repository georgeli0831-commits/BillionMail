"""Synthetic candidates through real controllers, Brave protocol and local filters."""
import time
ROOT = '/api/okwhip/v1/sourcing/'
FILTERS = {'schema_version': 1, 'website': 'any', 'public_email': 'any'}


def search_config(api):
    cfg = api.call('/api/askai/local_search/get_config', {})
    assert cfg['hasApiKey'] and not cfg.get('apiKey')
    return cfg


def initial(api):
    cfg = {'enabled': True, 'apiKey': 'synthetic-key-brave', 'storageRightsConfirmed': True}
    api.call('/api/askai/local_search/set_config', cfg)
    api.call('/api/askai/local_search/set_config', {**cfg, 'apiKey': ''})
    assert search_config(api)['storageRightsConfirmed'] is False, 'Browser input changed server-owned storage entitlement'
    preview = api.call('/api/askai/local_search/preview', {'query': 'synthetic cream dispenser distributor', 'count': 2, 'country': 'US', 'search_lang': 'en'})
    assert preview['ephemeral'] and preview['requests_used'] == 1 and len(preview['results']) == 1
    api.call('/api/askai/local_search/preview', {'query': 'synthetic', 'count': 11}, success=False)
    api.call('/api/contact/group/create', {'create_type': 1, 'name': 'QA synthetic candidates', 'description': 'Dedicated isolated QA only'})
    groups = api.call('/api/contact/group/list?page=1&page_size=100')['list']
    group = next(item['id'] for item in groups if item['name'] == 'QA synthetic candidates')
    config = {'group_id': group, 'allowed_sources': ['manual', 'web'], 'max_companies': 20, 'max_queries': 5, 'max_pages': 5, 'max_model_calls': 5, 'max_tokens': 3000, 'review_mode': 'owner', 'filters': FILTERS}
    strategy = api.call(ROOT + 'strategies/create', {'name': 'QA synthetic cream buyers', 'config': config, 'idempotency_key': 'qa-strategy-create'})
    sid, version = strategy['id'], strategy['version']
    for index, (country, name) in enumerate((('US', 'Synthetic Cream Dispenser Distributor'), ('CA', 'Synthetic Cream Dispenser Canadian Buyer'), ('US', 'Synthetic Garden Supplier'))):
        company = {'name': name, 'domain': 'qa-company-' + str(index) + '.example.org', 'country': country, 'state': 'CA', 'entity_role': 'buyer', 'company_type': 'distributor_wholesale', 'products': ['cream dispensers'] if index < 2 else ['garden lights']}
        api.call(ROOT + 'companies/create', {'strategy_id': sid, 'strategy_version': version, 'company': company, 'idempotency_key': 'qa-company-' + str(index)})
    filters = {**FILTERS, 'countries': ['US'], 'include_all': [{'term': 'cream dispenser', 'match': 'exact'}], 'company_types': ['distributor_wholesale']}
    page = api.call(ROOT + 'search/start', {'strategy_id': sid, 'strategy_version': version, 'filters': filters, 'limit': 20, 'idempotency_key': 'qa-local-search'})
    run = page['run']
    result = api.call(ROOT + 'search/results', {'run_id': run['id'], 'limit': 20})
    assert run['counts']['scanned'] == 3 and run['counts']['matched'] == 1
    assert len(result['hits']) == 1 and result['hits'][0]['name'] == 'Synthetic Cream Dispenser Distributor'
    discovery_input = discovery_request(sid, version)
    api.call(ROOT + 'search/discover', {'input': discovery_input, 'idempotency_key': 'qa-brave-without-rights'}, success=False)
    return {'strategy_id': sid, 'strategy_version': version, 'local_run_id': run['id'], 'three_synthetic_companies': True, 'keyword_country_type_filter': True, 'preview_without_storage_rights': True, 'persist_without_rights_refused': True, 'browser_rights_tamper_ignored': True, 'brave_blank_retains_key': True}


def discovery_request(sid, version):
    return {'strategy_id': sid, 'strategy_version': version, 'filters': FILTERS, 'query': 'synthetic cream dispenser distributor', 'count': 2, 'offset': 0, 'search_lang': 'en', 'ui_lang': 'en-US'}


def entitled(api, state):
    assert search_config(api)['storageRightsConfirmed'] is True
    discovery_input = discovery_request(state['strategy_id'], state['strategy_version'])
    discovery = api.call(ROOT + 'search/discover', {'input': discovery_input, 'idempotency_key': 'qa-brave-discover'})
    for _ in range(80):
        discovery = api.call(ROOT + 'search/discovery_get', {'run_id': discovery['id']})
        if discovery['status'] not in ('queued', 'running'):
            break
        time.sleep(.25)
    assert discovery['status'] == 'completed' and discovery['requests_used'] == 1 and len(discovery['results']) == 1, 'Brave real-protocol discovery failed'
    assert discovery['results'][0]['url'] == 'https://qa-supplier.example.org/about'
    return {'discovery_id': discovery['id'], 'brave_protocol_request': True, 'synthetic_entitlement_phase': True}


def restart(api, state):
    search_config(api)
    run = api.call(ROOT + 'search/get', {'run_id': state['local_run_id']})
    discovery = api.call(ROOT + 'search/discovery_get', {'run_id': state['discovery_id']})
    assert run['counts']['matched'] == 1 and discovery['status'] == 'completed'
    return {'config_retained': True, 'local_results_retained': True, 'discovery_results_retained': True}
