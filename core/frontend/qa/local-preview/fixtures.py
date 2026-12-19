"""Synthetic read fixtures; no mail transport, credentials or external I/O."""
from copy import deepcopy
from admin_reads import admin_read

STAMP = 1795910400
DOMAIN = 'preview.example.invalid'
HTML = '''<!doctype html><html lang="zh-CN"><body style="font-family:sans-serif">
<h1>本地合成图文邮件</h1><p>仅供原版编辑器中文界面验收，不发送邮件。</p>
<img src="/fixture-image.svg" alt="合成食品制备示意图" width="240">
<p><a href="{{ UnsubscribeURL . }}">退订</a></p></body></html>'''
IMAGE = '''<svg xmlns="http://www.w3.org/2000/svg" width="480" height="240">
<rect width="480" height="240" fill="#edf7ef"/><path d="M160 90h160v95H160z" fill="#58a66d"/>
<text x="240" y="55" text-anchor="middle" font-family="sans-serif" font-size="24">合成预览图片</text>
<text x="240" y="220" text-anchor="middle" font-family="sans-serif" font-size="18">No real product or customer</text></svg>'''

TEMPLATES = [
    {'id': 101, 'temp_name': '合成预览 · HTML 图文邮件', 'subject': '合成验收 · 模板主题一', 'add_type': 0,
     'html_content': HTML, 'drag_data': '', 'chat_id': ''},
    {'id': 102, 'temp_name': '合成预览 · 模块式邮件', 'add_type': 1,
     'html_content': HTML, 'drag_data': '', 'chat_id': ''},
    {'id': 103, 'temp_name': '合成预览 · AI 邮件', 'subject': '合成验收 · 模板主题二', 'add_type': 2,
     'html_content': HTML, 'drag_data': '', 'chat_id': 'fixture-chat'},
]
for template in TEMPLATES:
    template.update(create_time=STAMP, update_time=STAMP)

GROUP = {'id': 201, 'name': '合成食品服务客户组', 'description': '无真实联系人，仅供界面预览',
         'create_time': STAMP, 'update_time': STAMP, 'token': 'synthetic-group-token',
         'double_optin': 1, 'total_count': 2, 'active_count': 2, 'unsubscribe_count': 0,
         'welcome_mail_id': 0, 'confirm_mail_id': 0, 'success_url': '', 'confirm_url': '',
         'already_url': '', 'subscribe_link': '', 'subscribe_form': ''}
PROVIDER = {'supplierTitle': '合成预览服务（未连接）', 'supplierName': 'preview',
            'baseUrl': 'http://127.0.0.1:4360/disabled-ai', 'baseUrlExample': '',
            'isUseUrlExample': False, 'apiKey': '', 'home': '', 'help': '',
            'status': False, 'icon': '', 'sort': 1}
MODELS = [{'modelId': 'synthetic-not-connected', 'supplierName': 'preview',
           'capability': ['text'], 'title': '合成模型 · 无真实 AI 调用',
           'status': False, 'max_tokens': 4096}]
DOMAIN_INFO = {'domain': DOMAIN, 'id': 301, 'default': 1, 'is_default': 1,
               'hasbrandinfo': 1, 'urls': [], 'a_record': '127.0.0.1',
               'mailboxes': 0, 'mailbox_quota': 0, 'quota': 0, 'rate_limit': 0,
               'create_time': STAMP, 'active': 1, 'email': 'preview@example.invalid',
               'current_usage': 0, 'black_check_log': '', 'dns_records': {},
               'cert_info': {}, 'multi_ip_domains': None,
               'black_check_result': {'time': STAMP, 'results': 'synthetic', 'ip': '',
                                      'tested': 0, 'passed': 0, 'invalid': 0,
                                      'blacklisted': 0, 'black_list': []}}


def chat_messages():
    return [{'role': 'user', 'content': '展示合成图文邮件，不调用真实模型。'},
            {'role': 'assistant', 'content': '这是固定预览结果，并非实际 AI 输出。\n```html\n' + HTML + '\n```',
             'usage': {'completion_tokens': 0, 'prompt_tokens': 0, 'total_tokens': 0}}]


def page(items):
    return {'list': deepcopy(items), 'total': len(items)}


def overview():
    dashboard = {'bounce_rate': 0, 'bounced': 0, 'click_rate': 0, 'clicked': 0,
                 'delivered': 12, 'delivery_rate': 100, 'open_rate': 0, 'opened': 0,
                 'sends': 12, 'delayed_queue': 0}
    return {'dashboard': dashboard,
            'mail_providers': [dict(dashboard, mail_provider='合成数据 · example.invalid')],
            'send_mail_chart': {'column_type': 'hourly',
                                'dashboard': dict(dashboard, failed=0, failure_rate=0),
                                'data': [{'x': STAMP + hour * 3600, 'delivered': 1,
                                          'failed': 0, 'sends': 1} for hour in range(12)]},
            'open_rate_chart': {'column_type': 'hourly', 'data': []},
            'click_rate_chart': {'column_type': 'hourly', 'data': []},
            'bounce_rate_chart': {'column_type': 'hourly', 'data': []}}


def fixture_read(method, path, params):
    """Return (found, payload). Only exact read routes are allowlisted."""
    static = {
        ('GET', '/api/get_validate_code'): {'mustValidateCode': False},
        ('GET', '/api/settings/get_version'): {'version': '4.9 · 本地合成预览'},
        ('GET', '/api/domains/all'): [deepcopy(DOMAIN_INFO)],
        ('GET', '/api/domains/list'): page([DOMAIN_INFO]),
        ('GET', '/api/overview'): overview(),
        ('GET', '/api/overview/failed'): page([]),
        ('GET', '/api/postfix_queue/list'): [],
        ('GET', '/api/postfix_queue/get_config'): {},
        ('GET', '/api/email_template/list'): page(TEMPLATES),
        ('GET', '/api/email_template/all'): deepcopy(TEMPLATES),
        ('GET', '/api/contact/group/list'): page([GROUP]),
        ('GET', '/api/contact/group/all'): [deepcopy(GROUP)],
        ('GET', '/api/contact/group/info'): deepcopy(GROUP),
        ('GET', '/api/contact/list'): page([]),
        ('GET', '/api/contact/list_ndp'): page([]),
        ('GET', '/api/contact/trend'): [],
        ('GET', '/api/tags/all'): [],
        ('GET', '/api/tags/list'): page([]),
        ('GET', '/api/abnormal_recipient/list'): page([]),
        ('GET', '/api/abnormal_recipient/check_switch'): {'check_switch': False},
        ('POST', '/api/askai/supplier/list'): [deepcopy(PROVIDER)],
        ('POST', '/api/askai/supplier/models'): deepcopy(MODELS),
        ('POST', '/api/askai/supplier/get_supplier_config'): deepcopy(PROVIDER),
        ('POST', '/api/askai/supplier/status'): {'is_configured': False},
        ('POST', '/api/askai/chat/get_chat_list'): [],
        ('POST', '/api/askai/chat/get_html'): {'html_content': HTML},
        ('POST', '/api/contact/group/contact_count'): {'count': 2},
        ('POST', '/api/contact/group/tag_contact_count'): {'count': 0},
    }
    if (method, path) in static:
        return True, static[(method, path)]
    if method == 'GET' and path == '/api/email_template/get':
        selected = str(params.get('id', params.get('template_id', '101')))
        return True, deepcopy(next((t for t in TEMPLATES if str(t['id']) == selected), TEMPLATES[0]))
    if method == 'POST' and path == '/api/askai/chat/info':
        return True, {'chatId': 'fixture-chat', 'title': '合成 AI 图文邮件预览',
                      'domain': DOMAIN, 'modelId': MODELS[0]['modelId'],
                      'supplierName': 'preview', 'messages': chat_messages(), 'files': [],
                      'prompt': '', 'create_time': STAMP, 'update_time': STAMP}
    return admin_read(method, path)
