"""Tests only the synthetic preview boundary; not production suppression logic."""
import json
import test_server
from u1_fixture import SuppressionPreview


class SuppressionPreviewTests(test_server.PreviewBoundaryTests):
    def setUp(self):
        super().setUp()
        self.server.u1_preview = SuppressionPreview()

    def u1(self, method, action, data=None):
        status, body, _ = self.request(method, '/api/okwhip/v1/suppressions/' + action, data,
                                      {'Authorization': 'Bearer synthetic-preview-token'})
        return status, json.loads(body)['data']

    # Base assertions exercise original empty task fixtures, so keep their
    # default-off server and add separate opt-in U1 tests below.
    def test_remaining_original_navigation_reads_have_exact_shapes(self):
        self.server.u1_preview = None
        super().test_remaining_original_navigation_reads_have_exact_shapes()

    def test_opt_in_capability_and_no_sending_or_import(self):
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertIs(version['okwhip_u1_enabled'], True)
        self.assertEqual(self.request('GET', '/api/okwhip/v1/suppressions/list')[0], 403)
        for path in ['/api/okwhip/v1/suppressions/import_d1', '/api/batch_mail/api/send']:
            self.assertEqual(self.request('POST', path, {})[0], 405)
        self.server.u1_preview = None
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertNotIn('okwhip_u1_enabled', version)
        self.assertEqual(self.u1('GET', 'list')[0], 404)
        self.assertEqual(self.u1('POST', 'add', {})[0], 405)

    def test_synthetic_add_retry_first_record_and_explicit_remove(self):
        params = dict(kind='email', value='new@example.invalid', reason='合成停止联系',
                      source='admin_ui', idempotency_key='synthetic-add-key')
        status, first = self.u1('POST', 'add', params)
        self.assertEqual(status, 200)
        self.assertEqual(self.u1('POST', 'add', params)[1], first)
        duplicate = dict(params, source='other_source', idempotency_key='synthetic-duplicate-key')
        self.assertEqual(self.u1('POST', 'add', duplicate)[1], first)
        self.assertEqual(self.u1('POST', 'add', dict(params, reason='Changed'))[0], 409)
        self.assertEqual(self.u1('POST', 'add', dict(params, value='real@example.com'))[0], 409)
        removal = dict(id=first['id'], confirm=False, idempotency_key='synthetic-remove-key')
        self.assertEqual(self.u1('POST', 'remove', removal)[0], 400)
        removal['confirm'] = True
        status, result = self.u1('POST', 'remove', removal)
        self.assertEqual(status, 200)
        self.assertTrue(result['removed'])
        self.assertEqual(self.u1('POST', 'remove', removal)[1], result)
        status, page = self.u1('GET', 'list?q=new&limit=50&offset=0')
        self.assertEqual((status, page['total']), (200, 0))

    def test_only_synthetic_addresses_and_domain_matches(self):
        params = dict(kind='email', value='real@example.com', reason='Synthetic',
                      source='admin_ui', idempotency_key='synthetic-real-denied')
        self.assertEqual(self.u1('POST', 'add', params)[0], 400)
        _, result = self.u1('POST', 'check', {'recipient': 'person@sub.blocked.example.invalid'})
        self.assertTrue(result['suppressed'])
        _, result = self.u1('POST', 'check', {'recipient': 'person@unblocked.example.invalid'})
        self.assertFalse(result['suppressed'])
