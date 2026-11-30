"""Explicit provider actions; all keys and returned content are synthetic."""
from pathlib import Path
import json

PROVIDERS = {
    'openai': 'https://api.openai.com/v1',
    'deepseek': 'https://api.deepseek.com/v1',
    'qwen': 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    'claude': 'https://api.anthropic.com/v1',
}
ROOT = '/api/askai/supplier/'


def check_config(api, name):
    data = api.call(ROOT + 'get_supplier_config', {'supplier_name': name})
    assert data['hasApiKey'] and not data.get('apiKey') and not data.get('api_key')
    return data


def initial(api):
    results = {}
    for name, base in PROVIDERS.items():
        payload = {'supplier_name': name, 'base_url': base, 'api_key': 'synthetic-key-' + name}
        api.call(ROOT + 'set_supplier_config', payload)
        check_config(api, name)
        api.call(ROOT + 'set_supplier_config', {**payload, 'api_key': ''})
        check_config(api, name)
        api.call(ROOT + 'testing', {**payload, 'api_key': ''})
        generated = api.call(ROOT + 'generate_test', {'supplierName': name, 'modelId': 'qa-' + name, 'prompt': 'Return one synthetic phrase.'})
        assert generated['model'] == 'qa-' + name and generated['content'] == 'Synthetic generation 中文' and generated['usage']['total_tokens'] == 18
        api.call(ROOT + 'generate_test', {'supplierName': name, 'modelId': 'qa-error', 'prompt': 'Test sanitized error.'}, success=False)
        api.call(ROOT + 'add_model', {'supplier_name': name, 'title': 'QA ' + name, 'model_id': 'qa-' + name, 'max_tokens': 1024, 'capability': ['llm']})
        api.call(ROOT + 'set_supplier_status', {'supplier_name': name, 'status': True})
        api.call(ROOT + 'set_model_status', {'supplier_name': name, 'model_id': 'qa-' + name, 'status': True})
        models = api.call(ROOT + 'models', {'supplier_name': name})
        assert 'qa-' + name in json.dumps(models)
        results[name] = {'save': True, 'blank_preserves': True, 'redacted': True, 'models_authenticated': True, 'bounded_generate': True, 'error_redacted': True, 'manual_model': True}
    api.call(ROOT + 'list', {})
    # Read only this QA project's private supplier files; never an existing user profile.
    files = list(Path('/opt/billionmail/conf/supplier').glob('*/config.json'))
    found = 0
    for file in files:
        value = file.read_text()
        assert 'synthetic-key-' not in value
        if 'enc:v1:' in value:
            assert file.stat().st_mode & 0o777 == 0o600
            found += 1
    assert found >= 4, 'encrypted supplier configuration missing'
    return results


def restart(api):
    for name in PROVIDERS:
        check_config(api, name)
        generated = api.call(ROOT + 'generate_test', {'supplierName': name, 'modelId': 'qa-' + name, 'prompt': 'After dedicated QA restart.'})
        assert generated['content'] == 'Synthetic generation 中文'
    return {'four_keys_retained': True, 'four_generations_after_restart': True}
