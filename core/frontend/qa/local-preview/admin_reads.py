"""Exact synthetic reads for the remaining original navigation pages."""
from copy import deepcopy


def system_info():
    return {
        'admin_username': 'preview（合成账号）',
        'billionmail_hostname': 'preview.example.invalid', 'safe_path': '/preview',
        'db_name': '', 'db_user': '', 'db_pass': '', 'redis_pass': '', 'redis_port': '',
        'ipv4_network': '', 'fail2ban': False, 'server_ip': '127.0.0.1',
        'retention_days': 7, 'ip_whitelist_enable': False, 'ip_whitelist': [],
        'manage_ports': {'http': 4360, 'https': 4360,
                         'command_https': '本地合成预览，不执行服务命令',
                         'command_http': '本地合成预览，不执行服务命令'},
        'manage_timezone': {'timezone': 'Asia/Singapore',
                            'command': '本地合成预览，不更改时区 TIME ZONE'},
        'ssl': {'cert_path': '', 'key_path': '', 'certPem': '', 'privateKey': '',
                'notAfter': '2030-01-01T00:00:00Z', 'notBefore': '2026-01-01T00:00:00Z',
                'issuer': '', 'subject': '', 'dns_names': [], 'serial_number': '',
                'is_ca': False, 'issuer_common_name': '', 'subject_common_name': '',
                'version': 0, 'status': False},
        'reverse_proxy_domain': {'current_url': 'http://127.0.0.1:4360', 'reverse_proxy': ''},
        'api_doc_swagger': {'api_doc_enabled': False, 'api_doc_url': '',
                            'api_token': '', 'swagger_url': ''},
        'blacklist_config': {'auto_scan_enabled': False, 'alert_enabled': False,
                             'alert_settings': {'name': '', 'sender_email': '',
                                                'smtp_password': '', 'smtp_server': '',
                                                'smtp_port': 465, 'recipient_list': []}},
    }


def admin_read(method, path):
    empty = {'list': [], 'total': 0}
    routes = {
        ('GET', '/api/batch_mail/task/list'): empty,
        ('GET', '/api/batch_mail/api/list'): empty,
        ('GET', '/api/batch_mail/api/overview_stats'): {
            'total_send': 0, 'avg_delivery_rate': 0, 'avg_open_rate': 0,
            'avg_click_rate': 0, 'avg_bounce_rate': 0, 'avg_unsub_rate': 0,
            'total_unsubscribe': 0},
        ('GET', '/api/mailbox/list'): empty,
        ('GET', '/api/relay/list'): empty,
        ('GET', '/api/relay/get_unbound_domains'): [
            {'domain': 'preview.example.invalid', 'is_bound': False}],
        ('GET', '/api/operation_log/list'): empty,
        ('GET', '/api/operation_log/type_list'): {'preview': '合成预览'},
        ('GET', '/api/operation_log/output/latest'): '本地合成预览：无真实服务器日志。',
        ('GET', '/api/settings/get_system_config'): system_info(),
        ('GET', '/api/settings/get_timezone_list'): {
            'Asia': ['Singapore', 'Shanghai'], 'Etc': ['UTC']},
        ('GET', '/api/docker_api/list'): [],
        ('GET', '/api/mail_bcc/list'): empty,
        ('GET', '/api/mail_forward/list'): empty,
        ('POST', '/api/services/get_config'): {'content': '# 仅为合成预览，未读取真实配置。\n'},
    }
    if (method, path) in routes:
        return True, deepcopy(routes[(method, path)])
    return False, None
