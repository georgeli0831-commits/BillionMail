"""Synthetic owner UI boundary only; no real credentials, users or MCP grants."""
import json
import test_server
from um_fixture import DISPLAY_ONLY, McpPreview, SCOPES


class McpPreviewTests(test_server.PreviewBoundaryTests):
    def setUp(self):
        super().setUp()
        self.server.um_preview = McpPreview()

    def um(self, method, action, data=None, token='synthetic-preview-token'):
        status, body, _ = self.request(method, '/api/okwhip/v1/mcp/' + action, data,
                                      {'Authorization': 'Bearer '+token})
        return status, json.loads(body)['data']

    def issue(self, **changes):
        data = dict(client_id='claude-desktop', scopes=list(SCOPES), valid_days=30,
                    confirm=True, idempotency_key='synthetic-ui-issue')
        data.update(changes)
        return self.um('POST', 'issue', data)

    def test_optin_default_off_and_fixed_allowlist(self):
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertIs(version['okwhip_mcp_enabled'], True)
        self.assertIs(version['okwhip_u1_enabled'], True)
        self.assertEqual(self.um('GET', 'clients')[1]['available_scopes'], SCOPES)
        for path in ['/api/batch_mail/api/send', '/api/contact/group/import',
                     '/api/okwhip/v1/mcp/proxy', '/api/okwhip/v1/mcp/token',
                     '/api/okwhip/v1/suppressions/import_d1']:
            self.assertEqual(self.request('POST', path, {})[0], 405)
        self.server.um_preview = None
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertNotIn('okwhip_mcp_enabled', version)
        self.assertEqual(self.um('GET', 'clients')[0], 404)
        self.assertEqual(self.issue()[0], 405)

    def test_metadata_never_contains_display_secret_or_verifier(self):
        status, data = self.um('GET', 'clients')
        self.assertEqual(status, 200)
        self.assertEqual([row['last_used_at'] for row in data['clients']], [0, 0, 0])
        self.assertNotIn(DISPLAY_ONLY, json.dumps(data))
        self.assertNotIn('verifier', json.dumps(data))
        self.assertEqual(self.request('GET', '/api/okwhip/v1/mcp/clients')[0], 403)

    def test_explicit_confirmation_bounded_issue_and_once_only_retry(self):
        before = len(self.um('GET', 'clients')[1]['clients'])
        self.assertEqual(self.issue(confirm=False)[0], 400)
        self.assertEqual(len(self.um('GET', 'clients')[1]['clients']), before)
        for changes in [dict(valid_days=0), dict(valid_days=91), dict(valid_days=True),
                        dict(scopes=['send_mail']), dict(scopes=[]), dict(client_id='unknown')]:
            self.assertEqual(self.issue(**changes)[0], 400)
        status, result = self.issue()
        self.assertEqual(status, 200)
        self.assertIs(result['created'], True)
        self.assertEqual(result['token'], DISPLAY_ONLY)
        status, retry = self.issue()
        self.assertEqual(status, 200)
        self.assertIs(retry['created'], False)
        self.assertNotIn('token', retry)
        self.assertEqual(self.issue(valid_days=60)[0], 409)
        self.assertEqual(self.um('GET', 'clients', token=DISPLAY_ONLY)[0], 403)
        _, listed = self.um('GET', 'clients')
        self.assertEqual(len(listed['clients']), before+1)
        self.assertNotIn(DISPLAY_ONLY, json.dumps(listed))
        self.assertEqual(self.issue(idempotency_key='synthetic-next-intent')[0], 409)

    def test_expired_needs_revoke_and_revoke_retries_are_idempotent(self):
        row = self.server.um_preview.clients[0]
        row['expires_at'] = row['created_at']+1
        self.assertEqual(self.issue(client_id='codex-desktop')[0], 409)
        data = dict(id=row['id'], confirm=False, idempotency_key='synthetic-revoke')
        self.assertEqual(self.um('POST', 'revoke', data)[0], 400)
        self.assertEqual(row['revoked_at'], 0)
        data['confirm'] = True
        first = self.um('POST', 'revoke', data)
        self.assertEqual(first[0], 200)
        self.assertEqual(self.um('POST', 'revoke', data), first)
        self.assertEqual(self.issue(client_id='codex-desktop')[0], 200)

    def test_failures_are_not_empty_success_and_do_not_mutate(self):
        for state in ['disabled', 'forbidden', 'unavailable']:
            self.server.um_preview.state = state
            self.assertIn(self.um('GET', 'clients')[0], [403, 503])
            self.assertIn(self.issue()[0], [403, 503])
        self.assertEqual(len(self.server.um_preview.clients), 3)
        self.server.um_preview.state = 'ready'
        self.server.um_preview.clients = []
        self.assertEqual(self.um('GET', 'clients')[1]['clients'], [])
