"""Owner API operations inside this QA core only; stdout is private control data."""
import json
import sys

sys.path.insert(0, '/qa')
from api_client import API

SCOPES = ['sourcing_search_config_status', 'sourcing_search_preview']
ROOT = '/api/okwhip/v1/mcp/'


def main():
    api = API()
    if sys.argv[1] == 'prepare':
        for provider in ('brave', 'serper'):
            state = api.call('/api/askai/local_search/set_config', {
                'provider': provider, 'enabled': True,
                'apiKey': 'synthetic-key-' + provider})
            assert state['hasApiKey'] and state['enabled']
        tokens = []
        for client in ('codex-search', 'claude-search', 'legacy-wa'):
            scopes = SCOPES if client != 'legacy-wa' else ['whatsapp_metadata', 'whatsapp_drafts_save']
            value = api.call(ROOT + 'issue', {'client_id': client, 'scopes': scopes,
                             'confirm': True, 'valid_days': 1,
                             'idempotency_key': 'qa-mcp-issue-' + client})
            assert value['created'] and value['token'].startswith('bmcp_')
            assert set(value['scopes']) == set(scopes)
            tokens.append({'client_id': client, 'id': value['id'], 'token': value['token']})
        print(json.dumps({'pass': True, 'tokens': tokens}))
    elif sys.argv[1] == 'revoke':
        ids = json.load(sys.stdin)
        assert isinstance(ids, list) and len(ids) == 2 and all(type(i) is int and i > 0 for i in ids)
        for token_id in ids:
            value = api.call(ROOT + 'revoke', {'id': token_id, 'confirm': True,
                             'idempotency_key': 'qa-mcp-revoke-' + str(token_id)})
            assert value['revoked'] and value['id'] == token_id
        print(json.dumps({'pass': True, 'revoked': len(ids)}))
    else:
        raise ValueError('unsupported QA phase')


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(json.dumps({'pass': False, 'error_type': type(error).__name__}))
        raise SystemExit(1)
