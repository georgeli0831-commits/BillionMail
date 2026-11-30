"""QA-only process bootstrap, not an alternate production broker or env switch."""
import http.client
import socket
import ssl
import sys
from pathlib import Path

production = Path('/opt/billionmail/local-ai/broker')
if not production.is_dir():
    production = Path(__file__).resolve().parents[2] / 'deploy/local-ai/broker'
sys.path.insert(0, str(production))
import server
import upstream
import ui_proxy
from provider_fixture import start, MODELS
from search_fixture import SEARCH_HOSTS

CERTS = Path('/qa-certs')
ALLOWED = set(MODELS) | set(SEARCH_HOSTS) | {'api.search.brave.com', 'qa-supplier.example.org'}


def resolve_fixture(host):
    if host not in ALLOWED:
        raise upstream.Refused('QA_UNDECLARED_HOST')
    return ['127.0.0.1']


class FixtureHTTPS(http.client.HTTPSConnection):
    def __init__(self, host, address):
        assert host in ALLOWED and address == '127.0.0.1'
        context = ssl.create_default_context(cafile=str(CERTS / 'ca.pem'))
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        super().__init__(host, timeout=30, context=context)

    def connect(self):
        sock = socket.create_connection(('127.0.0.1', 9443), self.timeout)
        self.sock = self._context.wrap_socket(sock, server_hostname=self.host)


if __name__ == '__main__':
    fixture = start(CERTS)
    upstream.resolve_public = resolve_fixture
    upstream.PinnedHTTPS = FixtureHTTPS
    # The production proxy target stays compiled/fixed; only this QA bootstrap
    # points at its separately declared internal subnet.
    ui_proxy.CORE = ('172.29.252.12', 80)
    try:
        server.main()
    finally:
        fixture.shutdown()
