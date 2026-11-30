"""Local API client executed only inside the dedicated QA core container."""
import hashlib
import http.client
import http.cookiejar
import json
import os
import ssl
import urllib.error
import urllib.request
from pathlib import Path


class API:
    def __init__(self):
        cert = Path('/etc/ssl/mail/cert.pem').read_text()
        expected = ssl.PEM_cert_to_DER_cert(cert)
        context = ssl.create_default_context(cafile='/etc/ssl/mail/cert.pem')
        context.verify_flags |= ssl.VERIFY_X509_PARTIAL_CHAIN

        class Pinned(http.client.HTTPSConnection):
            def connect(self):
                super().connect()
                if self.sock.getpeercert(binary_form=True) != expected:
                    self.close();raise ssl.SSLCertVerificationError('QA core leaf mismatch')

        class Handler(urllib.request.HTTPSHandler):
            def https_open(self, req):
                return self.do_open(Pinned, req, context=context)

        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}), Handler(), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.token = ''
        self.raw('/' + os.environ['SafePath'], None)
        data = self.call('/api/login', {'username': os.environ['ADMIN_USERNAME'], 'password': os.environ['ADMIN_PASSWORD']})
        self.token = data['token']
        assert self.token

    def raw(self, path, payload):
        headers = {'Accept': 'application/json', 'Host': '127.0.0.1:4362'}
        if self.token:
            headers['Authorization'] = 'Bearer ' + self.token
        if payload is not None:
            headers['Content-Type'] = 'application/json'
        req = urllib.request.Request('https://127.0.0.1:443' + path, data=None if payload is None else json.dumps(payload).encode(), headers=headers)
        try:
            with self.client.open(req, timeout=75) as response:
                return response.status, response.headers.get('Content-Type', ''), response.read(4 * 1024 * 1024)
        except urllib.error.HTTPError as error:
            return error.code, error.headers.get('Content-Type', ''), error.read(4096)

    def call(self, path, payload=None, success=True):
        status, _, raw = self.raw(path, payload)
        data = json.loads(raw)
        detail = str(data.get('msg') or data.get('message') or '')
        for name in ('openai', 'deepseek', 'qwen', 'claude', 'brave'):
            detail = detail.replace('synthetic-key-' + name, '[redacted]')
        assert status == 200 and bool(data.get('success')) == success, ('API rejected ' + path + ' status=' + str(status) + ' appcode=' + str(data.get('code')) + ' ' + detail[:180])
        assert 'synthetic-key-' not in raw.decode(), 'API leaked a fixture credential'
        assert 'enc:v1:' not in raw.decode(), 'API leaked encrypted credential material'
        return data.get('data')


def sha(value):
    return hashlib.sha256(value.encode()).hexdigest()
