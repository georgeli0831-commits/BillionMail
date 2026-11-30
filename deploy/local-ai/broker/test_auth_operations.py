"""Synthetic sign-in operation policy tests. No DNS, sockets or accounts."""
import unittest
from urllib.parse import urlencode, urlsplit

from auth_operations import validate_auth

FORM = {'grant_type': 'authorization_code', 'code': 'synthetic-code', 'client_id': 'synthetic-client',
        'client_secret': 'synthetic-secret', 'redirect_uri': 'https://console.example.org/api/okwhip/auth/google/callback',
        'code_verifier': 'A' * 43}
CT = {'content-type': 'application/x-www-form-urlencoded'}


def check(url, method='GET', headers=None, body=b''):
    u = urlsplit(url)
    return validate_auth(u, u.hostname, method, headers or {}, body)


class AuthOperationsTests(unittest.TestCase):
    def test_three_allowed_operations(self):
        self.assertIsNone(check('https://www.googleapis.com/oauth2/v3/certs'))
        self.assertIsNone(check('https://team-1.cloudflareaccess.com/cdn-cgi/access/certs'))
        self.assertIsNone(check('https://oauth2.googleapis.com/token', 'POST', CT, urlencode(FORM).encode()))
        local = dict(FORM, redirect_uri='http://127.0.0.1:4361/api/okwhip/auth/google/callback')
        self.assertIsNone(check('https://oauth2.googleapis.com/token', 'POST', CT, urlencode(local).encode()))

    def test_other_hosts_paths_methods_refused(self):
        for url, method in (('https://www.googleapis.com/oauth2/v3/userinfo', 'GET'),
                            ('https://openidconnect.googleapis.com/v1/userinfo', 'GET'),
                            ('https://team.cloudflareaccess.com/cdn-cgi/access/get-identity', 'GET'),
                            ('https://evil.example.org/cdn-cgi/access/certs', 'GET'),
                            ('https://a.b.cloudflareaccess.com/cdn-cgi/access/certs', 'GET'),
                            ('https://www.googleapis.com/oauth2/v3/certs?x=1', 'GET'),
                            ('https://oauth2.googleapis.com/token', 'GET'),
                            ('https://oauth2.googleapis.com/revoke', 'POST')):
            with self.subTest(url=url), self.assertRaises(ValueError):
                check(url, method, CT if method == 'POST' else {}, urlencode(FORM).encode() if method == 'POST' else b'')

    def test_token_form_is_exact(self):
        cases = [dict(FORM, grant_type='refresh_token'), {k: v for k, v in FORM.items() if k != 'code_verifier'},
                 dict(FORM, scope='x'), dict(FORM, code_verifier='short'),
                 dict(FORM, redirect_uri='https://console.example.org/other'),
                 dict(FORM, redirect_uri='http://console.example.org/api/okwhip/auth/google/callback')]
        for form in cases:
            with self.subTest(form=form), self.assertRaises(ValueError):
                check('https://oauth2.googleapis.com/token', 'POST', CT, urlencode(form).encode())
        with self.assertRaises(ValueError):
            check('https://oauth2.googleapis.com/token', 'POST', {'content-type': 'application/json'}, urlencode(FORM).encode())
        with self.assertRaises(ValueError):
            check('https://oauth2.googleapis.com/token', 'POST', CT, (urlencode(FORM) + '&code=again').encode())

    def test_credential_headers_refused(self):
        for header in ('authorization', 'x-api-key', 'x-subscription-token'):
            with self.subTest(header=header), self.assertRaises(ValueError):
                check('https://www.googleapis.com/oauth2/v3/certs', 'GET', {header: 'synthetic'})


if __name__ == '__main__':
    unittest.main()
