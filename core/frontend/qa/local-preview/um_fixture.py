"""Opt-in owner-page demo. Memory only; display strings cannot authenticate."""
from copy import deepcopy
import json
import threading
import time

SCOPES = ['suppression_check', 'suppression_add', 'get_task_overview',
          'get_api_overview_stats', 'get_task_send_count_summary']
DISPLAY_ONLY = 'SYNTHETIC_ONLY_NOT_AUTHENTICATING_DO_NOT_CONFIGURE'


class McpPreview:
    def __init__(self, state='ready'):
        self.state = state
        now = int(time.time())
        self.clients = [dict(id=1, client_id='codex-desktop', account_id=901,
                             scopes=list(SCOPES), created_at=now-86400,
                             expires_at=now+86400*29, revoked_at=0, last_used_at=0),
                        dict(id=2, client_id='claude-desktop', account_id=902,
                             scopes=list(SCOPES), created_at=now-86400*40,
                             expires_at=now-86400*10, revoked_at=now-86400, last_used_at=0),
                        dict(id=3, client_id='archived-preview', account_id=903,
                             scopes=[SCOPES[0]], created_at=now-86400*40,
                             expires_at=now-86400*10, revoked_at=0, last_used_at=0)]
        self.operations = {}
        self.lock = threading.Lock()

    def api(self, method, path, params, token):
        if method == 'GET' and path == '/api/settings/get_version':
            if self.state == 'unavailable':
                return 503, None, '合成功能状态读取失败'
            return 200, {'version': '4.9 · UM 本地合成预览', 'okwhip_u1_enabled': True,
                         'okwhip_mcp_enabled': self.state != 'disabled'}, ''
        if not path.startswith('/api/okwhip/v1/mcp/'):
            return None
        allowed = {('GET', '/api/okwhip/v1/mcp/clients'),
                   ('POST', '/api/okwhip/v1/mcp/issue'),
                   ('POST', '/api/okwhip/v1/mcp/revoke')}
        if (method, path) not in allowed:
            return 405, None, '拒绝非合成业主页操作'
        if token != 'Bearer synthetic-preview-token' or self.state == 'forbidden':
            return 403, None, '仅接受本地合成业主预览会话'
        if self.state != 'ready':
            return 503, None, '合成接入状态不可用'
        with self.lock:
            if method == 'GET':
                return 200, {'clients': deepcopy(self.clients), 'available_scopes': list(SCOPES),
                             'agent_address': '127.0.0.1:18951'}, ''
            return self.write(path, params)

    def write(self, path, params):
        key = params.get('idempotency_key')
        if (params.get('confirm') is not True or not isinstance(key, str) or
                not 8 <= len(key) <= 128):
            return 400, None, '合成操作须明确确认并提供操作编号'
        signature = json.dumps([path, params], ensure_ascii=False, sort_keys=True)
        if key in self.operations:
            previous, result = self.operations[key]
            if previous != signature:
                return 409, None, '同一操作编号对应了不同合成内容'
            replay = deepcopy(result)
            if path.endswith('/issue'):
                replay['created'] = False
            return 200, replay, '仅重复读取内存合成结果，不含密钥'
        if path.endswith('/issue'):
            client, scopes, days = (params.get(name) for name in ['client_id', 'scopes', 'valid_days'])
            if (client not in ['codex-desktop', 'claude-desktop'] or not isinstance(scopes, list) or
                    not scopes or any(scope not in SCOPES for scope in scopes) or
                    len(set(scopes)) != len(scopes) or type(days) is not int or not 1 <= days <= 90):
                return 400, None, '无效的合成客户端、工具范围或有效期'
            if any(row['client_id'] == client and not row['revoked_at'] for row in self.clients):
                return 409, None, '合成记录仍需先撤销'
            now = int(time.time())
            row = dict(id=max(row['id'] for row in self.clients)+1, client_id=client,
                       account_id=904+len(self.clients), scopes=list(scopes), created_at=now,
                       expires_at=now+days*86400, revoked_at=0, last_used_at=0)
            self.clients.insert(0, row)
            result = dict(row, created=True)
            self.operations[key] = signature, deepcopy(result)
            return 200, dict(result, token=DISPLAY_ONLY), '仅合成展示字符串，不能认证'
        if type(params.get('id')) is not int or params['id'] <= 0:
            return 400, None, '无效合成记录编号'
        row = next((row for row in self.clients if row['id'] == params['id']), None)
        if row is None:
            return 404, None, '合成记录不存在'
        if not row['revoked_at']:
            row['revoked_at'] = int(time.time())
        result = dict(id=row['id'], revoked=True)
        self.operations[key] = signature, deepcopy(result)
        return 200, result, '仅修改本地预览进程内存'
