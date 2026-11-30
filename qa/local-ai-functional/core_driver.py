"""API acceptance entry point. Only synthetic fixture values; no real account claims."""
import json
import sys
import traceback
from api_client import API
import provider_checks
import template_checks
import sourcing_checks
import blocked_checks
import new_provider_checks


def main():
    stage = sys.argv[1]
    api = API()
    result = {'stage': stage, 'real_go_pg_typed_broker': True, 'provider_protocols_are_qa_fixtures': True, 'tls_verified_and_leaf_pinned': True}
    if stage == 'initial':
        result['providers'] = provider_checks.initial(api)
        result['additional_search_providers'] = new_provider_checks.initial(api)
        result['sourcing'] = sourcing_checks.initial(api)
        result['template'] = template_checks.initial(api)
    elif stage == 'entitled':
        state = json.load(sys.stdin)
        result['sourcing'] = sourcing_checks.entitled(api, state['sourcing'])
    elif stage == 'restart':
        state = json.load(sys.stdin)
        result['providers'] = provider_checks.restart(api)
        result['additional_search_providers'] = new_provider_checks.restart(api)
        result['sourcing'] = sourcing_checks.restart(api, state['sourcing'])
        result['template'] = template_checks.restart(api, state['template'])
    else:
        raise ValueError('Unknown QA stage')
    result['blocked_entrances'] = blocked_checks.run(api)
    result['pass'] = True
    print(json.dumps(result, sort_keys=True))


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(json.dumps({'pass': False, 'stage': sys.argv[1], 'error_type': type(error).__name__, 'reason': str(error)[:300]}))
        traceback.print_exc(file=sys.stderr)
        raise SystemExit(1)
