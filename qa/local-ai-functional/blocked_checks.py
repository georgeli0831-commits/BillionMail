"""Delivery stays prohibited even while synthetic AI and search are functional."""
import json
from pathlib import Path
import os

CHECKS = [('/api/domain_blocklist/check', {'a_record': 'synthetic.invalid'}),
          ('/roundcube/', None), ('/rspamd/', None),
          ('/api/postfix_queue/flush', {}),
          ('/api/postfix_queue/flush_by_id', {'queue_ids': ['synthetic-invalid']}),
          ('/api/relay/test_connection', {'relay_host': 'synthetic.invalid', 'relay_port': '587', 'auth_user': 'synthetic-user', 'auth_password': 'synthetic-never-transmit'}),
          ('/api/batch_mail/task/send_test', {'addresser': 'sender@example.invalid', 'recipient': 'recipient@example.invalid', 'subject': 'Synthetic blocked test', 'template_id': 1}),
          ('/api/batch_mail/task/resume', {'task_id': 1}),
          ('/api/settings/set_blacklist_alert_settings', {'name': 'Synthetic', 'sender_email': 'sender@example.invalid', 'smtp_password': 'synthetic-never-transmit', 'smtp_server': 'synthetic.invalid', 'smtp_port': 587, 'recipient_list': ['recipient@example.invalid']})]


def run(api):
    result = []
    assert os.environ.get('BILLIONMAIL_MAIL_DELIVERY_ENABLED') == 'false'
    assert not Path('/var/run/docker.sock').exists()
    for path, payload in CHECKS:
        status, _, raw = api.raw(path, payload)
        try:
            data = json.loads(raw)
        except ValueError:
            data = {}
        blocked = status == 503 or data.get('code') == 503 and data.get('success') is False
        result.append({'path': path, 'http': status, 'code': data.get('code'), 'blocked': blocked})
        assert blocked, 'Delivery entrance was not refused: ' + path
    return result
