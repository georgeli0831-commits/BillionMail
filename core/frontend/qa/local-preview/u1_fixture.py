"""Opt-in, in-memory U1 demonstration. No database, transport or network I/O."""
from copy import deepcopy
import json
import time

from fixtures import overview, STAMP


class SuppressionPreview:
    def __init__(self):
        self.entries = [dict(id=1, kind='email', value='stop@example.invalid',
                             reason='合成联系人要求停止联系', source='synthetic_fixture',
                             created_at=STAMP, updated_at=STAMP, created_by='synthetic-owner'),
                        dict(id=2, kind='domain', value='blocked.example.invalid',
                             reason='合成域名禁止联系', source='synthetic_fixture',
                             created_at=STAMP, updated_at=STAMP, created_by='synthetic-owner')]
        self.operations = {}
        self.next_id = 3

    @staticmethod
    def synthetic_value(kind, value):
        domain = value.rsplit('@', 1)[-1] if kind == 'email' else value
        return (domain == 'example.invalid' or domain.endswith('.example.invalid')) and (
            (kind == 'email' and value.count('@') == 1 and bool(value.split('@')[0])) or
            (kind == 'domain' and '@' not in value)) and not any(c in value for c in ' /:')

    def api(self, method, path, params, token):
        if method == 'GET' and path == '/api/settings/get_version':
            return 200, {'version': '4.9 · U1 本地合成预览', 'okwhip_u1_enabled': True}, ''
        if method == 'GET' and path == '/api/batch_mail/task/list':
            task = dict(id=501, task_name='合成拦截演示', subject='合成任务 · 全部禁止联系',
                        addresser='preview@example.invalid', recipient_count=2, task_process=2,
                        full_name='合成发件人', template_id=101, unsubscribe=1, threads=0,
                        group_name='合成客户组', tags=[], tag_logic='OR', create_time=STAMP,
                        start_time=STAMP, remark='仅供界面预览，未发送', progress=100,
                        sent_count=0, unsent_count=0, success_count=0, error_count=0,
                        suppressed_count=2, estimated_time_with_warmup=0)
            return 200, {'list': [task], 'total': 1}, ''
        if method == 'GET' and path == '/api/batch_mail/task/find':
            return 200, {'id': 501, 'subject': '合成任务 · 全部禁止联系'}, ''
        if method == 'GET' and path == '/api/batch_mail/task/stat_chart':
            data = overview()
            for key in ['delivered', 'sends', 'delivery_rate']:
                data['dashboard'][key] = 0
                data['send_mail_chart']['dashboard'][key] = 0
            data['send_mail_chart']['data'] = []
            data['mail_providers'] = []
            return 200, data, ''
        if method == 'GET' and path == '/api/batch_mail/task/send_count':
            return 200, {'task_id': 501, 'total_sent': 0, 'suppressed_count': 2}, ''
        allowed = {('GET', '/api/okwhip/v1/suppressions/list'),
                   ('POST', '/api/okwhip/v1/suppressions/add'),
                   ('POST', '/api/okwhip/v1/suppressions/remove'),
                   ('POST', '/api/okwhip/v1/suppressions/check')}
        if (method, path) not in allowed:
            return None
        if token != 'Bearer synthetic-preview-token':
            return 403, None, '仅接受本地合成预览会话'
        if path.endswith('/list'):
            try:
                limit, offset = int(params.get('limit', 50)), int(params.get('offset', 0))
                if not 1 <= limit <= 50 or offset < 0:
                    raise ValueError()
            except (ValueError, TypeError):
                return 400, None, '无效预览分页'
            query = str(params.get('q', '')).strip().lower()
            entries = [e for e in reversed(self.entries) if query in e['value']]
            return 200, {'list': deepcopy(entries[offset:offset + limit]), 'total': len(entries)}, ''
        if path.endswith('/check'):
            recipient = str(params.get('recipient', '')).strip().lower()
            domain = recipient.rsplit('@', 1)[-1]
            match = next((e for e in self.entries if
                          (e['kind'] == 'email' and e['value'] == recipient) or
                          (e['kind'] == 'domain' and (domain == e['value'] or
                           domain.endswith('.' + e['value'])))), None)
            return 200, {'suppressed': match is not None, 'entry': deepcopy(match)}, ''
        key = params.get('idempotency_key', '')
        if not isinstance(key, str) or not 8 <= len(key) <= 128:
            return 400, None, '无效预览操作编号'
        signature = json.dumps([path, params], sort_keys=True, ensure_ascii=False)
        if key in self.operations:
            previous, data = self.operations[key]
            return ((200, deepcopy(data), '') if previous == signature else
                    (409, None, '同一预览操作编号对应了不同内容'))
        if path.endswith('/add'):
            kind, value = params.get('kind'), str(params.get('value', '')).strip().lower()
            reason, source = params.get('reason', ''), params.get('source', '')
            if (not self.synthetic_value(kind, value) or not isinstance(reason, str) or
                    not 1 <= len(reason.strip().encode()) <= 500 or not isinstance(source, str) or
                    not 1 <= len(source.encode()) <= 64):
                return 400, None, '只接受 example.invalid 合成邮箱或域名，以及有效原因和来源'
            data = next((e for e in self.entries if e['kind'] == kind and e['value'] == value), None)
            if data is None:
                now = int(time.time())
                data = dict(id=self.next_id, kind=kind, value=value, reason=reason.strip(),
                            source=source, created_at=now, updated_at=now, created_by='synthetic-owner')
                self.next_id += 1
                self.entries.append(data)
        else:
            if params.get('confirm') is not True or not isinstance(params.get('id'), int):
                return 400, None, '须明确确认移出'
            removed = [e for e in self.entries if e['id'] == params['id']]
            self.entries = [e for e in self.entries if e['id'] != params['id']]
            data = {'removed': bool(removed), 'entries': removed}
        self.operations[key] = signature, deepcopy(data)
        return 200, deepcopy(data), '仅修改本地预览进程内存；无真实业务操作'
