"""Local U3 browser fixture: original Vue, real JWT/Go/isolated PostgreSQL.

External research and messaging are off. Only exact sourcing/WhatsApp paths
reach Go; other pages use the existing read-only synthetic preview inventory.
"""
import functools
import http.client
import importlib.util
import os
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

spec = importlib.util.spec_from_file_location(
    'um_acceptance', Path(__file__).with_name('acceptance-ui.py'))
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)

SOURCE_PREFIX = '/api/okwhip/v1/sourcing/'
SOURCE_ACTIONS = {
    'strategies/list', 'strategies/get', 'strategies/create', 'strategies/update',
    'companies/list', 'companies/get', 'companies/create', 'companies/update',
    'companies/exclude', 'companies/approve', 'contacts/add', 'evidence/add',
    'imports/preview', 'imports/commit',
    'search/start', 'search/get', 'search/results', 'search/provider_status',
    'search/discover', 'search/discovery_get',
    'ai/start', 'ai/get', 'ai/result', 'ai/cancel', 'ai/metadata',
}
WHATSAPP_PREFIX = '/api/okwhip/v1/whatsapp/'
WHATSAPP_ACTIONS = {
    'metadata', 'identities/list', 'identities/get', 'identities/create',
    'identities/update', 'identities/consent', 'identities/block', 'notes/add',
    'drafts/save', 'tasks/save', 'tasks/complete', 'timeline/list',
    'drafts/list', 'tasks/list',
    'acquisition/start', 'acquisition/get', 'acquisition/results', 'acquisition/transfer',
}
WORKSPACE_PATHS = {SOURCE_PREFIX: SOURCE_ACTIONS, WHATSAPP_PREFIX: WHATSAPP_ACTIONS}
PROVIDER_SETTINGS = '/api/okwhip/mail/provider/settings'
SYNTHETIC_TEST_BATCH = '/api/batch_mail/task/send_test_batch'
BULK_MODE = os.environ.get('U3_BULK_BROWSER_PREVIEW') == 'true'
BULK_ACTIONS = {
    'batches/list', 'batches/companies', 'batches/mail_preview',
    'batches/mail_manual_preview', 'batches/mail_manual_submit',
    'batches/mail_review_submit', 'batches/mail_review_list', 'batches/mail_review_get',
    'batches/mail_consent_get', 'batches/mail_consent_record', 'batches/mail_consent_revoke',
    'batches/mail_campaign_preview', 'batches/mail_campaign_queue',
}
if BULK_MODE:
    # Real fixture sourcing routes, with no external AI/search/WhatsApp actions.
    WORKSPACE_PATHS = {SOURCE_PREFIX: (SOURCE_ACTIONS - {
        action for action in SOURCE_ACTIONS if action.startswith(('search/', 'ai/'))
    }) | BULK_ACTIONS}
BODY_LIMIT = 4 * 1024 * 1024
LABEL = 'U3 本机合成验收 · 真 Go / 隔离 PostgreSQL · 不发送邮件'


class Handler(base.AcceptanceHandler):
    def do_POST(self):
        if not self.local_request():
            return
        if not any(urlsplit(self.path).path.startswith(prefix) for prefix in WORKSPACE_PATHS):
            return super().do_POST()
        lengths = self.headers.get_all('Content-Length', [])
        if len(lengths) != 1 or not re.fullmatch(r'[0-9]+', lengths[0]):
            self.close_connection = True
            return self.reply(400, None, LABEL)
        length = int(lengths[0])
        if length > BODY_LIMIT:
            self.close_connection = True
            return self.reply(413, None, LABEL)
        raw = self.rfile.read(length)
        if len(raw) != length:
            self.close_connection = True
            return self.reply(400, None, LABEL)
        self.forward_source(raw)

    def api(self, params):
        parsed = urlsplit(self.path)
        if any(parsed.path.startswith(prefix) for prefix in WORKSPACE_PATHS):
            return self.reply(405, None, LABEL)
        if BULK_MODE and self.command == 'GET' and parsed.path == PROVIDER_SETTINGS:
            if parsed.query or parsed.fragment:
                return self.reply(400, None, LABEL)
            return self.forward_local(None)
        if BULK_MODE and self.command == 'POST' and parsed.path == SYNTHETIC_TEST_BATCH:
            recipients = params.get('recipients')
            request_id = params.get('request_id')
            if (parsed.query or parsed.fragment or params.get('confirmed') is not True
                    or self.headers.get('X-Okwhip-Login') != '1'
                    or not isinstance(request_id, str) or not re.fullmatch(r'[0-9a-f-]{36}', request_id)
                    or not isinstance(recipients, list) or not 2 <= len(recipients) <= 3
                    or not all(isinstance(email, str) and re.fullmatch(r'[a-z0-9.-]+@preview\.example\.invalid', email)
                               for email in recipients)
                    or len(set(recipients)) != len(recipients)):
                return self.reply(400, None, LABEL)
            return self.reply(200, {
                'request_id': request_id,
                'results': [{'recipient': email, 'status': 'accepted', 'provider_id': 'synthetic-preview'}
                            for email in recipients],
            }, LABEL)
        if self.command == 'GET' and parsed.path == '/api/settings/get_version':
            return self.reply(200, {
                'version': '4.9 · 群发本机合成验收' if BULK_MODE else '4.9 · U3 本机合成验收',
                'okwhip_u1_enabled': True,
                'okwhip_u3_enabled': True, 'okwhip_mcp_enabled': False,
                'okwhip_u2_enabled': False,
                'okwhip_search_enabled': os.environ.get('BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED') == 'true',
                'okwhip_u5_enabled': os.environ.get('BILLIONMAIL_OKWHIP_U5_ENABLED') == 'true',
                'okwhip_w1_enabled': os.environ.get('BILLIONMAIL_OKWHIP_W1_ENABLED') == 'true',
                'okwhip_w2_enabled': os.environ.get('BILLIONMAIL_OKWHIP_W2_ENABLED') == 'true',
            }, LABEL)
        return super().api(params)

    def forward_source(self, raw):
        parsed = urlsplit(self.path)
        route = next(((prefix, actions) for prefix, actions in WORKSPACE_PATHS.items()
                      if parsed.path.startswith(prefix)), None)
        if (route is None or parsed.query or parsed.fragment or
                parsed.path.removeprefix(route[0]) not in route[1] or
                len(raw) > BODY_LIMIT or self.command != 'POST'):
            return self.reply(400, None, LABEL)
        return self.forward_local(raw)

    def forward_local(self, raw):
        parsed = urlsplit(self.path)
        headers = {'Content-Type': 'application/json'}
        authorization = self.headers.get('Authorization')
        if authorization is not None:
            headers['Authorization'] = authorization
        connection = http.client.HTTPConnection(
            '127.0.0.1', self.server.owner_port, timeout=25)
        try:
            connection.request(self.command, parsed.path, body=raw, headers=headers)
            response = connection.getresponse()
            body = response.read(16 * 1024 * 1024 + 1)
            if 300 <= response.status < 400 or len(body) > 16 * 1024 * 1024:
                raise ValueError('response refused')
            self.send_response(response.status)
            self.send_header('Content-Type', 'application/json; charset=utf-8')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (OSError, ValueError, http.client.HTTPException):
            self.close_connection = True
            self.reply(502, None, '合成 Go 服务不可用；请核对记录后再重试')
        finally:
            connection.close()


def main():
    try:
        port_ui = int(os.environ.get('U3_PREVIEW_PORT') or '4360')
        if not 1024 <= port_ui <= 65535 or (BULK_MODE and port_ui == 4360):
            raise ValueError('invalid separate preview port')
        port, jwt = base.load_manifest(os.environ['UM_ACCEPTANCE_MANIFEST'])
        root = base.FRONTEND / 'dist-local-preview'
        if not (root / 'index.html').is_file():
            raise ValueError('fixture build required')
        handler = functools.partial(Handler, directory=str(root))
        with base.AcceptanceServer(('127.0.0.1', port_ui), handler, port, jwt) as server:
            server.serve_forever()
    except (KeyError, OSError, ValueError, TypeError):
        sys.stderr.write('U3 local preview failed to start.\n')
        raise SystemExit(1) from None


if __name__ == '__main__':
    main()
