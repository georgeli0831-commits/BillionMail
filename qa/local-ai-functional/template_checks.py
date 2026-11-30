"""Original chat/template controllers only; no direct database mutations."""
from api_client import sha
import json
from pathlib import Path


def non_ai_drafts(api):
    # Original EmailEditor 1.0 maps with synthetic text and a fragment-only link.
    # No mail domain, remote image or external resource is created.
    drag = (Path(__file__).parent / 'drag_seed.json').read_text().strip()
    assert json.loads(drag)['version'] == '1.0'
    results = []
    for kind, title, html, render in (
        (0, 'QA synthetic HTML draft', '<!DOCTYPE html><html><body><h1>QA 纯HTML草稿</h1></body></html>', ''),
        (1, 'QA synthetic module draft', '<table><tr><td><p>QA 合成模块式草稿</p></td></tr></table>', drag),
    ):
        template_id = api.call('/api/email_template/create', {'temp_name': title, 'add_type': kind, 'html_content': html, 'drag_data': render})['id']
        loaded = api.call('/api/email_template/get?id=' + str(template_id))
        assert loaded['add_type'] == kind and loaded['html_content'] == html and loaded['drag_data'] == render and not loaded.get('chat_id')
        results.append({'template_id': template_id, 'add_type': kind, 'html_sha256': sha(html), 'drag_sha256': sha(render)})
    return results


def initial(api):
    name = 'QA synthetic AI template'
    chat = api.call('/api/askai/chat/create_chat', {'domain': 'draft.local.invalid', 'add_type': 99, 'temp_name': name})['chatId']
    template = api.call('/api/email_template/create', {'temp_name': name, 'add_type': 2, 'chat_id': chat, 'html_content': ''})['id']
    status, kind, raw = api.raw('/api/askai/chat/chat', {'chatId': chat, 'supplier_name': 'claude', 'model_id': 'qa-claude', 'content': 'Create one synthetic Chinese HTML email in a fenced code block.', 'is_text': False})
    assert status == 200 and 'text/event-stream' in kind and b'"is_end":true' in raw.replace(b' ', b''), 'SSE generation did not complete'
    generated = api.call('/api/askai/chat/get_html', {'chatId': chat})['html_content']
    assert '<h1>Synthetic QA email 中文</h1>' in generated
    saved = '<!DOCTYPE html><html><body><h1>QA 手动确认草稿</h1><p>Synthetic edited email, never sent.</p></body></html>'
    api.call('/api/askai/chat/modify_html', {'chatId': chat, 'content': saved})
    reload = api.call('/api/email_template/get?id=' + str(template))
    assert reload['html_content'] == saved and reload['chat_id'] == chat
    return {'chat_id': chat, 'template_id': template, 'generated_sha256': sha(generated), 'saved_sha256': sha(saved), 'native_claude_sse': True, 'controller_save_reload': True, 'draft_context_only': 'draft.local.invalid', 'mail_domain_created': False, 'other_templates': non_ai_drafts(api)}


def restart(api, state):
    html = api.call('/api/askai/chat/get_html', {'chatId': state['chat_id']})['html_content']
    template = api.call('/api/email_template/get?id=' + str(state['template_id']))
    assert sha(html) == state['saved_sha256'] and sha(template['html_content']) == state['saved_sha256']
    for draft in state['other_templates']:
        loaded = api.call('/api/email_template/get?id=' + str(draft['template_id']))
        assert loaded['add_type'] == draft['add_type'] and sha(loaded['html_content']) == draft['html_sha256'] and sha(loaded['drag_data']) == draft['drag_sha256']
    return {'chat_file_retained': True, 'pg_template_retained': True, 'html_and_module_templates_retained': True, 'no_mail_domain_needed': True}
