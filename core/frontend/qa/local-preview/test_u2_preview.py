"""Opt-in authoring hints stay synthetic and cannot issue or consume tokens."""
import json
import unittest

import test_server


class UnsubscribeHintPreviewTests(unittest.TestCase):
    setUp = test_server.PreviewBoundaryTests.setUp
    tearDown = test_server.PreviewBoundaryTests.tearDown
    request = test_server.PreviewBoundaryTests.request

    def test_opt_in_capability_and_template_states(self):
        self.server.u2_preview = True
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertIs(version['okwhip_u2_enabled'], True)
        templates = json.loads(self.request('GET', '/api/email_template/all')[1])['data']
        self.assertEqual([row['id'] for row in templates], [101, 102, 103, 104, 105])
        self.assertIn('hidden', templates[-1]['html_content'])
        self.assertNotIn('__UNSUBSCRIBE_URL__', templates[-2]['html_content'])
        self.server.u2_preview = False
        version = json.loads(self.request('GET', '/api/settings/get_version')[1])['data']
        self.assertNotIn('okwhip_u2_enabled', version)

    def test_real_mutations_remain_denied(self):
        self.server.u2_preview = True
        for path in ['/api/okwhip/unsubscribe', '/api/batch_mail/api/send',
                     '/api/email_template/update', '/api/contact/group/import']:
            self.assertEqual(self.request('POST', path, {})[0], 405, path)
        self.assertEqual(self.request('GET', '/api/okwhip/unsubscribe?token=fake')[0], 404)


if __name__ == '__main__':
    unittest.main()
