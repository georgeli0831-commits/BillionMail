"""Original chat/template controllers only; no direct database mutations."""
from api_client import sha


def initial(api):
    name = 'QA synthetic AI template'
    chat = api.call('/api/askai/chat/create_chat', {'domain': 'qa-supplier.example.org', 'add_type': 99, 'temp_name': name})['chatId']
    template = api.call('/api/email_template/create', {'temp_name': name, 'add_type': 2, 'chat_id': chat, 'html_content': ''})['id']
    status, kind, raw = api.raw('/api/askai/chat/chat', {'chatId': chat, 'supplier_name': 'claude', 'model_id': 'qa-claude', 'content': 'Create one synthetic Chinese HTML email in a fenced code block.', 'is_text': False})
    assert status == 200 and 'text/event-stream' in kind and b'"is_end":true' in raw.replace(b' ', b''), 'SSE generation did not complete'
    generated = api.call('/api/askai/chat/get_html', {'chatId': chat})['html_content']
    assert '<h1>Synthetic QA email 中文</h1>' in generated
    saved = '<!DOCTYPE html><html><body><h1>QA 手动确认草稿</h1><p>Synthetic edited email, never sent.</p></body></html>'
    api.call('/api/askai/chat/modify_html', {'chatId': chat, 'content': saved})
    reload = api.call('/api/email_template/get?id=' + str(template))
    assert reload['html_content'] == saved and reload['chat_id'] == chat
    return {'chat_id': chat, 'template_id': template, 'generated_sha256': sha(generated), 'saved_sha256': sha(saved), 'native_claude_sse': True, 'controller_save_reload': True}


def restart(api, state):
    html = api.call('/api/askai/chat/get_html', {'chatId': state['chat_id']})['html_content']
    template = api.call('/api/email_template/get?id=' + str(state['template_id']))
    assert sha(html) == state['saved_sha256'] and sha(template['html_content']) == state['saved_sha256']
    return {'chat_file_retained': True, 'pg_template_retained': True}
