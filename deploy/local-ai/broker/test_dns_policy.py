"""Proxy compatibility must preserve the original all-address SSRF boundary."""
import unittest
from unittest.mock import patch
import policy


def rows(*addresses):
    return [(2, 1, 6, '', (address, 443)) for address in addresses]


class DNSPolicyTests(unittest.TestCase):
    def test_only_all_fake_mapping_answers_use_doh(self):
        with patch('policy.socket.getaddrinfo', return_value=rows('198.18.1.2', '198.19.2.3')), patch('policy.resolve_doh', return_value=['8.8.8.8', '2001:4860:4860::8888']) as resolver:
            self.assertEqual(policy.resolve_public('api.openai.com'), ['8.8.8.8', '2001:4860:4860::8888'])
            resolver.assert_called_once_with('api.openai.com')

    def test_public_system_dns_never_uses_an_extra_resolver(self):
        with patch('policy.socket.getaddrinfo', return_value=rows('8.8.8.8')), patch('policy.resolve_doh') as resolver:
            self.assertEqual(policy.resolve_public('api.openai.com'), ['8.8.8.8'])
            resolver.assert_not_called()

    def test_mixed_fake_and_private_or_public_is_refused_without_doh(self):
        for other in ('127.0.0.1', '10.1.1.1', '169.254.169.254', '8.8.8.8', '::1'):
            with self.subTest(other=other), patch('policy.socket.getaddrinfo', return_value=rows('198.18.1.2', other)), patch('policy.resolve_doh') as resolver:
                with self.assertRaises(policy.Refused): policy.resolve_public('api.openai.com')
                resolver.assert_not_called()

    def test_every_doh_address_still_passes_original_policy(self):
        for other in ('127.0.0.1', '10.1.1.1', '169.254.169.254', '198.18.2.2', '::1', 'fe80::1', '2002::1'):
            with self.subTest(other=other), patch('policy.socket.getaddrinfo', return_value=rows('198.18.1.2')), patch('policy.resolve_doh', return_value=['8.8.8.8', other]):
                with self.assertRaises(policy.Refused): policy.resolve_public('api.openai.com')

    def test_doh_failure_has_no_private_or_direct_fallback(self):
        with patch('policy.socket.getaddrinfo', return_value=rows('198.18.1.2')), patch('policy.resolve_doh', side_effect=OSError('synthetic failure')):
            with self.assertRaisesRegex(policy.Refused, '^DNS_UNAVAILABLE$'): policy.resolve_public('api.openai.com')


if __name__ == '__main__': unittest.main()
