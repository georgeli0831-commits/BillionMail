"""Loopback-only checks for the preview boundary, not production API tests."""
import functools
import http.client
import json
from pathlib import Path
import tempfile
import threading
import unittest

from server import PreviewHandler, PreviewServer


class PreviewBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        Path(self.temp.name, 'index.html').write_text('<html>synthetic preview</html>')
        Path(self.temp.name, 'asset.js').write_text('/* local asset */')
        handler = functools.partial(PreviewHandler, directory=self.temp.name)
        self.server = PreviewServer(('127.0.0.1', 0), handler)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()
        self.temp.cleanup()

    def request(self, method, path, data=None, headers=None):
        connection = http.client.HTTPConnection('127.0.0.1', self.server.server_port, timeout=2)
        body = None if data is None else json.dumps(data)
        connection.request(method, path, body, headers or {})
        response = connection.getresponse()
        result = response.status, response.read(), dict(response.getheaders())
        connection.close()
        return result

    def test_original_assets_and_spa_routes(self):
        for path in ['/overview', '/template/ai-template/fixture-chat', '/asset.js']:
            status, body, headers = self.request('GET', path)
            self.assertEqual(status, 200)
            self.assertIn("connect-src 'self'", headers['Content-Security-Policy'])
            self.assertNotIn(b'https://', body)
        self.assertEqual(self.request('GET', '/../server.py')[0], 403)
        self.assertEqual(self.request('GET', '/missing.js')[0], 404)

    def test_exact_synthetic_reads_and_memory_language(self):
        status, body, _ = self.request('GET', '/api/overview')
        result = json.loads(body)
        self.assertEqual(status, 200)
        self.assertTrue(result['fixture'])
        self.assertEqual(result['data']['dashboard']['sends'], 12)
        self.assertEqual(self.request('POST', '/api/languages/set', {'language': 'en'})[0], 200)
        language = json.loads(self.request('GET', '/api/languages/get')[1])
        self.assertEqual(language['data']['current_language'], 'en')
        for preserved in ['de', 'tr']:
            self.assertEqual(self.request('POST', '/api/languages/set', {'language': preserved})[0], 200)
            current = json.loads(self.request('GET', '/api/languages/get')[1])['data']
            self.assertEqual(current['current_language'], preserved)
        self.assertEqual({item['name'] for item in current['available_languages']},
                         {'zh', 'en', 'ja', 'de', 'tr'})
        self.assertEqual(self.request('POST', '/api/languages/set', {'language': 'invalid'})[0], 400)
        self.assertEqual(self.request('POST', '/api/askai/supplier/list', {})[0], 200)
        domains = json.loads(self.request('GET', '/api/domains/list')[1])['data']
        self.assertEqual(domains['list'][0]['hasbrandinfo'], 1)
        self.assertEqual(domains['list'][0]['domain'], 'preview.example.invalid')
        status = json.loads(self.request('POST', '/api/askai/supplier/status', {})[1])['data']
        self.assertFalse(status['is_configured'])
        html = json.loads(self.request('POST', '/api/askai/chat/get_html', {})[1])['data']
        self.assertIn('html_content', html)
        chat = json.loads(self.request('POST', '/api/askai/chat/info', {'chatId': 'fixture-chat'})[1])['data']
        self.assertEqual(len(chat['messages']), 2)

    def test_mutations_and_unknown_routes_refused(self):
        for path in ['/api/batch_mail/api/send', '/api/batch_mail/api/batch_send',
                     '/api/docker_api/restart', '/api/email_template/create',
                     '/api/email_template/update', '/api/file/upload',
                     '/api/askai/supplier/testing', '/api/askai/chat/chat',
                     '/api/askai/project/upload_image', '/api/contact/group/import']:
            status, body, _ = self.request('POST', path, {})
            self.assertEqual(status, 405, path)
            self.assertFalse(json.loads(body)['success'])
        self.assertEqual(self.request('GET', '/api/unknown')[0], 404)
        self.assertEqual(self.request('DELETE', '/api/contact/delete')[0], 405)

    def test_remaining_original_navigation_reads_have_exact_shapes(self):
        for path in ['/batch_mail/task/list', '/batch_mail/api/list', '/mailbox/list',
                     '/relay/list', '/operation_log/list', '/mail_bcc/list', '/mail_forward/list']:
            status, body, _ = self.request('GET', '/api' + path)
            self.assertEqual(status, 200, path)
            self.assertEqual(json.loads(body)['data'], {'list': [], 'total': 0})
        settings = json.loads(self.request('GET', '/api/settings/get_system_config')[1])['data']
        self.assertEqual(settings['db_pass'], '')
        self.assertEqual(settings['api_doc_swagger']['api_token'], '')
        self.assertEqual(settings['manage_timezone']['timezone'], 'Asia/Singapore')
        stats = json.loads(self.request('GET', '/api/batch_mail/api/overview_stats')[1])['data']
        self.assertEqual(stats['total_send'], 0)
        self.assertEqual(self.request('GET', '/api/settings/get_timezone_list')[0], 200)
        self.assertEqual(self.request('POST', '/api/services/get_config', {})[0], 200)
        self.assertEqual(self.request('POST', '/api/services/save_config', {})[0], 405)
        self.assertEqual(self.request('POST', '/api/settings/set_system_config_key', {})[0], 405)

    def test_host_origin_and_synthetic_login(self):
        self.assertEqual(self.request('GET', '/api/overview', headers={'Host': 'outside.invalid'})[0], 421)
        self.assertEqual(self.request('POST', '/api/login', {}, {'Origin': 'https://outside.invalid'})[0], 403)
        self.assertEqual(self.request('POST', '/api/login', {'username': 'real', 'password': 'no'})[0], 401)
        status, body, _ = self.request('POST', '/api/login',
                                     {'username': 'preview', 'password': 'synthetic-preview'})
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body)['data']['token'], 'synthetic-preview-token')
        self.assertEqual(self.request('POST', '/api/login', headers={'Content-Length': 'invalid'})[0], 400)


if __name__ == '__main__':
    unittest.main()
