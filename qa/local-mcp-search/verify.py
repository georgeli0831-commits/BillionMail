"""Read-only SQL/counter assertions; persist only metadata, hashes and counts."""
import json

BUSINESS = ('okwhip_sourcing_companies', 'bm_contacts',
            'okwhip_sourcing_discovery_runs', 'okwhip_sourcing_search_runs',
            'okwhip_whatsapp_identities', 'okwhip_whatsapp_drafts')


def snapshot(sql):
    return {table: int(sql('SELECT count(*) FROM ' + table)) for table in BUSINESS}


def audit(sql, token_values):
    raw = sql("SELECT COALESCE(json_agg(row_to_json(a)),'[]'::json) FROM okwhip_agent_calls a")
    attempts = sql("SELECT COALESCE(json_agg(row_to_json(a)),'[]'::json) FROM okwhip_agent_search_attempts a")
    for private in ['synthetic-key-', 'bmcp_', 'synthetic cream',
                    'sales@qa-supplier.example.org', 'https://wa.me/',
                    'qa-mcp-codex-search-preview', 'qa-mcp-claude-search-preview',
                    *token_values]:
        assert private not in raw + attempts, 'Private input/result was stored in audit'
    calls = json.loads(raw)
    rows = json.loads(attempts)
    assert len(calls) == 13, 'Unexpected audit count; do not silently retry'
    assert len(rows) == 2 and {row['client_id'] for row in rows} == {'codex-search', 'claude-search'}
    assert {row['provider'] for row in rows} == {'brave', 'serper'}
    assert all(row['status'] == 'reserved' for row in rows)
    assert sum(row['status'] == 'success' for row in calls) == 6
    assert sum(row['status'] == 'denied' for row in calls) == 5
    assert sum(row['status'] == 'failed' and row['result_ref'] == 'CONFLICT' for row in calls) == 2
    daily = json.loads(sql("SELECT json_agg(row_to_json(q)) FROM (SELECT client_id,request_count FROM okwhip_agent_search_daily ORDER BY client_id) q"))
    assert daily == [{'client_id': 'claude-search', 'request_count': 1}, {'client_id': 'codex-search', 'request_count': 1}]
    return {'call_count': len(calls), 'success': 6, 'scope_denied': 5,
            'duplicate_refused': 2, 'attempts': len(rows), 'daily': daily,
            'raw_inputs_keys_contacts_absent': True}


def providers(counters, used):
    expected = {'api.search.brave.com:search': 1, 'google.serper.dev:search': 1} if used else {}
    assert counters == expected, 'Unexpected provider calls; no fallback or duplicate request allowed'
    return dict(counters)
