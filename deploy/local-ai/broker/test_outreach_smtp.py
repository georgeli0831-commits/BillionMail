"""No external sockets. Even the SMTP peer uses an in-process socket pair."""
from contextlib import ExitStack
import os
import socket
import threading
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from outreach_smtp import Workspace, configured, open_workspace, signature
from server import Handler

TOKEN = 'a' * 64
SOURCE = '172.29.253.10'


def request(stamp=None, key=TOKEN):
    proof = str(stamp or int(time.time())) + '.' + 'b' * 48
    mac = signature(key, 'open', proof)
    raw = ('POST /v1/outreach-smtp HTTP/1.1\r\nHost: okwhip-broker\r\n'
           'Connection: Upgrade\r\nUpgrade: okwhip-smtp-v1\r\n'
           f'Content-Length: 0\r\nAuthorization: HMAC {proof}.{mac}\r\n\r\n')
    return raw.encode('ascii'), signature(key, 'ready', proof)


class WorkspaceTests(unittest.TestCase):
    def setUp(self):
        self.stack = ExitStack()
        self.addCleanup(self.stack.close)
        self.server = SimpleNamespace(core_ips={SOURCE}, workspace=Workspace(TOKEN), token='c' * 64)
        self.dial = self.stack.enter_context(patch('outreach_smtp.open_workspace'))
        self.dial.side_effect = AssertionError('attempted external connection')

    def connect(self, raw, peer=SOURCE):
        client, private = socket.socketpair()
        client.settimeout(2)
        self.addCleanup(private.close)
        self.addCleanup(client.close)
        def serve():
            with private:
                Handler(private, (peer, 1234), self.server)
        thread = threading.Thread(target=serve, daemon=True)
        thread.start()
        client.sendall(raw)
        return client

    def test_authentication_vectors(self):
        proof = '1700000000.' + 'b' * 48
        self.assertEqual(signature(TOKEN, 'open', proof),
                         'a2f90e6cac0ed6529b79fd41642240ee1e358fbdd87655c6dc0e84aa64583ca0')
        self.assertEqual(signature(TOKEN, 'ready', proof),
                         '5bb6df5bbd5d40ca9f4641a0e7e17f10a93a3d762bd83af9d42e49ae2a2b7711')

    def test_disabled_or_shared_secret(self):
        with patch.dict(os.environ, {}, clear=True):
            self.assertIsNone(configured(lambda path: self.fail('read token while off'), TOKEN))
            os.environ['BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED'] = 'true'
            with self.assertRaises(ValueError):
                configured(lambda path: TOKEN, TOKEN)
            with self.assertRaises(ValueError):
                configured(lambda path: '0' * 64, TOKEN)
            self.assertIsInstance(configured(lambda path: 'b' * 64, TOKEN), Workspace)
        self.server.workspace = None
        self.assertTrue(self.connect(request()[0]).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_not_called()

    def test_reject_wrong_peer_proof_framing_and_target(self):
        valid, _ = request()
        self.assertTrue(self.connect(valid, '172.29.253.11').recv(100).startswith(b'HTTP/1.1 403'))
        for raw in (
                request(key=self.server.token)[0], request(stamp=int(time.time())-30)[0],
                request(stamp=int(time.time())+30)[0],
                valid.replace(b'HMAC ', b'Bearer '), valid.replace(b'POST ', b'CONNECT '),
                valid.replace(b'POST ', b'PUT '), valid.replace(b'0\r\nAuth', b'1\r\nAuth'),
                valid.replace(b'Host: okwhip-broker', b'Host: smtp.gmail.com:587'),
                valid.replace(b'Host:', b'Target: smtp.example.org:587\r\nHost:'),
                valid.replace(b'Host:', b'Transfer-Encoding: chunked\r\nHost:'),
                valid.replace(b'Host:', b'Authorization: Bearer fake\r\nHost:'),
                valid.replace(b'outreach-smtp ', b'outreach-smtp?target=other '),
                valid.replace(b'outreach-smtp ', b'outreach-smtp/ ')):
            self.assertTrue(self.connect(raw).recv(100).startswith(b'HTTP/1.1 4'))
        self.dial.assert_not_called()

    def test_replay_fails_even_when_first_connection_failed(self):
        self.dial.side_effect = OSError('synthetic')
        raw = request()[0]
        self.assertTrue(self.connect(raw).recv(100).startswith(b'HTTP/1.1 502'))
        self.assertTrue(self.connect(raw).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_called_once_with()

    def test_fixed_destination_all_answers_checked(self):
        rows = [(2, 1, 6, '', ('8.8.8.8', 443))]
        with patch('policy.socket.getaddrinfo', return_value=rows) as resolve, patch('outreach_smtp.socket.socket') as make:
            open_workspace()
            self.assertEqual(resolve.call_args.args[0], 'smtp.gmail.com')
            make.return_value.connect.assert_called_once_with(('8.8.8.8', 587))
            rows.append((2, 1, 6, '', ('127.0.0.1', 443)))
            with self.assertRaises(ValueError):
                open_workspace()
            self.assertEqual(make.call_count, 1)

    def start(self):
        upstream, gmail = socket.socketpair()
        self.addCleanup(upstream.close)
        self.addCleanup(gmail.close)
        gmail.settimeout(2)
        self.dial.side_effect = None
        self.dial.return_value = upstream
        raw, proof = request()
        client = self.connect(raw)
        reader = client.makefile('rb')
        self.addCleanup(reader.close)
        self.assertEqual(reader.readline(), b'HTTP/1.1 101 Switching Protocols\r\n')
        self.assertEqual(reader.readline(), b'Connection: Upgrade\r\n')
        self.assertEqual(reader.readline(), b'Upgrade: okwhip-smtp-v1\r\n')
        self.assertEqual(reader.readline(), f'X-OKWhip-Proof: {proof}\r\n'.encode())
        self.assertEqual(reader.readline(), b'\r\n')
        gmail.sendall(b'220 ready\r\n')
        self.assertEqual(reader.readline(), b'220 ready\r\n')
        return gmail, client, reader

    def test_plaintext_auth_is_never_relayed(self):
        gmail, client, _ = self.start()
        client.sendall(b'AUTH PLAIN fake\r\n')
        self.assertEqual(gmail.recv(80), b'')

    def upgrade(self):
        gmail, client, reader = self.start()
        client.sendall(b'EHLO okwhiptrade.com\r\n')
        self.assertEqual(gmail.recv(80), b'EHLO okwhiptrade.com\r\n')
        gmail.sendall(b'250-test\r\n250 STARTTLS\r\n')
        self.assertEqual(reader.readline(), b'250-test\r\n')
        self.assertEqual(reader.readline(), b'250 STARTTLS\r\n')
        client.sendall(b'STARTTLS\r\n')
        self.assertEqual(gmail.recv(80), b'STARTTLS\r\n')
        gmail.sendall(b'220 Go ahead\r\n')
        self.assertEqual(reader.readline(), b'220 Go ahead\r\n')
        return gmail, client, reader

    def test_cleartext_after_upgrade_rejected(self):
        gmail, client, _ = self.upgrade()
        client.sendall(b'MAIL FROM:<test@example.org>\r\n')
        self.assertEqual(gmail.recv(80), b'')

    def test_tls_frames_relayed(self):
        gmail, client, reader = self.upgrade()
        raw = b'\x16\x03\x01\x00\x04test'
        client.sendall(raw)
        with gmail.makefile('rb') as upstream:
            self.assertEqual(upstream.read(len(raw)), raw)
        gmail.sendall(raw)
        self.assertEqual(reader.read(len(raw)), raw)
        client.shutdown(socket.SHUT_RDWR)
        self.assertEqual(gmail.recv(80), b'')


if __name__ == '__main__':
    unittest.main()
