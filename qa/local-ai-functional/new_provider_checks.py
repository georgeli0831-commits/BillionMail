"""Four additional search APIs through real Go controllers and typed broker."""
from pathlib import Path

PROVIDERS = ('serper', 'tavily', 'exa', 'hunter')
ROOT = '/api/askai/local_search/'
DOMAIN = 'qa-supplier.example.org'


def config(api, provider):
    value = api.call(ROOT + 'get_config', {'provider': provider})
    assert value['provider'] == provider and value['hasApiKey'] and value['enabled']
    assert not value.get('apiKey') and not value['storageRightsConfirmed']
    return value


def preview(api, provider):
    hunter = provider == 'hunter'
    payload = {'provider': provider, 'count': 4 if hunter else 2, 'country': 'US', 'search_lang': 'en', 'contact_channel': 'email' if hunter else 'whatsapp'}
    payload.update({'domain': DOMAIN} if hunter else {'query': 'synthetic cream distributor'})
    result = api.call(ROOT + 'preview', payload)
    assert result['provider'] == provider and result['provider_status'] == 'completed'
    assert result['ephemeral'] and result['requests_used'] == 1 and len(result['results']) == 1
    assert result['contact_channel'] == payload['contact_channel']
    contacts = result['results'][0]['contacts']
    if hunter:
        assert len(contacts) == 1 and contacts[0]['value'] == 'sales@' + DOMAIN
        assert contacts[0]['status'] == 'provider_reported' and contacts[0]['provider_status'] == 'valid' and contacts[0]['provenance'] == 'found'
        assert contacts[0]['sources'] == ['http://' + DOMAIN + '/contact']
    else:
        assert {contact['channel'] for contact in contacts} == {'email', 'whatsapp'}
        assert all(contact['status'] == 'unverified_search_result' for contact in contacts)
        wa = next(contact for contact in contacts if contact['channel'] == 'whatsapp')
        assert wa['value'] == 'https://wa.me/12025550100' and wa['sources'] == ['https://' + DOMAIN + '/contact']
    if provider in ('tavily', 'exa', 'hunter'):
        assert {'country', 'search_lang'}.issubset(result['unsupported_filters'])
    assert 'contact_channel_verification' in result['unsupported_filters']
    return {'ephemeral': True, 'explicit_request': True, 'contacts_keep_provenance': True,
            'found_only_hunter': hunter, 'canonical_unverified_whatsapp': not hunter,
            'unsupported_filters': result['unsupported_filters'],
            'contract_basis': 'public integration; account pending' if provider == 'serper' else 'documented protocol; account pending'}


def initial(api):
    result = {}
    for provider in PROVIDERS:
        default = api.call(ROOT + 'get_config', {'provider': provider})
        assert not default['enabled'] and not default['hasApiKey']
        api.call(ROOT + 'set_config', {'provider': provider, 'enabled': True, 'apiKey': 'synthetic-key-' + provider})
        config(api, provider)
        api.call(ROOT + 'set_config', {'provider': provider, 'enabled': True, 'apiKey': ''})
        config(api, provider)
        private = Path('/opt/billionmail/conf/supplier/.local-search-' + provider + '.json')
        value = private.read_text()
        assert 'synthetic-key-' not in value and 'enc:v1:' in value and private.stat().st_mode & 0o777 == 0o600
        result[provider] = preview(api, provider)
        result[provider].update({'encrypted_key_0600': True, 'blank_retains_key': True, 'public_config_redacted': True})
    return result


def restart(api):
    for provider in PROVIDERS:
        config(api, provider)
        preview(api, provider)
    return {'four_keys_retained': True, 'four_explicit_previews_after_restart': True}
