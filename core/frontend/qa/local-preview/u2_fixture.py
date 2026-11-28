"""Read-only U2 authoring hint fixtures; no token or real-mail endpoint."""
from copy import deepcopy
from fixtures import TEMPLATES, STAMP


def u2_read(method, path, params):
    if method != 'GET':
        return None
    if path == '/api/settings/get_version':
        return {'version': '4.9 · U2 本地合成预览',
                'okwhip_u1_enabled': True, 'okwhip_u2_enabled': True}
    templates = deepcopy(TEMPLATES)
    templates.extend([
        dict(id=104, temp_name='合成预览 · 缺少正文退订链接', add_type=0,
             html_content='<p>合成客户开发邮件，未发送。</p>', drag_data='', chat_id='',
             create_time=STAMP, update_time=STAMP),
        dict(id=105, temp_name='合成预览 · 隐藏退订链接', add_type=0,
             html_content='<a href="__UNSUBSCRIBE_URL__" hidden>退订</a>',
             drag_data='', chat_id='', create_time=STAMP, update_time=STAMP),
    ])
    if path == '/api/email_template/all':
        return templates
    if path == '/api/email_template/list':
        return {'list': templates, 'total': len(templates)}
    if path == '/api/email_template/get':
        selected = str(params.get('id', params.get('template_id', '101')))
        return next((t for t in templates if str(t['id']) == selected), templates[0])
    return None
