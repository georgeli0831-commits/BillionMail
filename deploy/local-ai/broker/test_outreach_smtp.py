"""No external sockets. Even the SMTP peer uses an in-process socket pair."""
from contextlib import ExitStack
import os
import socket
import threading
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from outreach_smtp import (ALI_IMAP, ALI_SMTP, ALI_SUBMIT, DIRECTMAIL, GMAIL, Workspace, configured,
                           open_workspace, signature)
from server import Handler

TOKEN = 'a' * 64
SOURCE = '172.29.253.10'
PINS = {'ALIMAIL_SMTP_IPV4': '8.8.8.8,8.8.4.4', 'ALIMAIL_IMAP_IPV4': '9.9.9.9'}


def request(stamp=None, key=TOKEN, route=GMAIL, nonce='b' * 48):
    proof = str(stamp or int(time.time())) + '.' + nonce
    mac = signature(key, 'open', proof, route)
    raw = (f'POST {route.path} HTTP/1.1\r\nHost: okwhip-broker\r\n'
           f'Connection: Upgrade\r\nUpgrade: {route.upgrade}\r\n'
           f'Content-Length: 0\r\nAuthorization: HMAC {proof}.{mac}\r\n\r\n')
    return raw.encode('ascii'), signature(key, 'ready', proof, route)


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
        for route, opening, ready in (
            (ALI_SMTP, '25d6007ef754f9549fbc59ad750b2ed500b5bb71334d93f0187a9eaa0c33ab03',
             'cc6b239e03d3508528d57fa838feee0e4555ef853c15cee8f32555be4a9ea6cf'),
            (ALI_IMAP, 'c627ceddbd05c99de293a91a9659924e3d53c707ec70bdcf5421a0ced2a4c74d',
             'b887657f5fd2c6e8aed9ca7d0d7c94c5b4bf0356c046e6562bcc4d54b7f46c55'),
            (ALI_SUBMIT, '953f3b709ed6c044ef97a581b1976e6731d3f5d572a7750abd2c8bc4a6845996',
             '442aa76617a1a0efa2cb6075dc741f4deadb4143106017ac845aa4784936fa70'),
        ):
            self.assertEqual(signature(TOKEN, 'open', proof, route), opening)
            self.assertEqual(signature(TOKEN, 'ready', proof, route), ready)

    def test_alimail_opt_in_and_production_allowlist(self):
        with patch.dict(os.environ, {}, clear=True):
            def production():
                return configured(lambda path: TOKEN, self.server.token, verification_only=True)
            os.environ['BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED'] = 'true'
            self.assertIsNone(production())
            os.environ['BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED'] = 'true'
            os.environ['BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED'] = '1'
            self.assertIsNone(production())
            for route in (ALI_SMTP, ALI_IMAP, ALI_SUBMIT):
                self.assertTrue(self.connect(request(route=route)[0]).recv(100).startswith(b'HTTP/1.1 403'))
            os.environ['BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED'] = 'true'
            with self.assertRaises(ValueError):
                production()
            os.environ.update(PINS)
            self.server.workspace = production()
            self.assertEqual(set(self.server.workspace.routes), {ALI_SMTP.path, ALI_IMAP.path})
            for route in (GMAIL, ALI_SUBMIT):
                self.assertTrue(self.connect(request(route=route)[0]).recv(100).startswith(b'HTTP/1.1 403'))
            with self.assertRaises(ValueError):
                configured(lambda path: TOKEN, TOKEN, verification_only=True)
        self.dial.assert_not_called()

    def test_production_submission_requires_dedicated_signature_and_smtp_pins(self):
        env = {**PINS, 'BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED': 'true',
               'BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED': 'true', 'BILLIONMAIL_OKWHIP_AMANDA_ENABLED': 'true'}
        def production():
            return configured(lambda path: TOKEN, self.server.token, pinned_submission=True)
        for key in env:
            with patch.dict(os.environ, {k: v for k, v in env.items() if k != key}, clear=True), self.assertRaises(ValueError):
                production()
        with patch.dict(os.environ, env, clear=True):
            self.server.workspace = production()
        for raw in (request(route=GMAIL)[0], request(route=ALI_SMTP)[0].replace(b'alimail-smtp', b'alimail-submit'),
                    request(route=ALI_SUBMIT, key=self.server.token)[0]):
            self.assertTrue(self.connect(raw).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_not_called()
        self.dial.side_effect = OSError('offline')
        valid = request(route=ALI_SUBMIT)[0]
        self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 502'))
        self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_called_once_with(ALI_SUBMIT, frozenset(PINS['ALIMAIL_SMTP_IPV4'].split(',')))

    def test_directmail_separate_pinned_submission(self):
        enabled = 'BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED'
        env = {**PINS, 'BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED': 'true',
               'BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED': 'true', 'BILLIONMAIL_OKWHIP_AMANDA_ENABLED': 'true'}
        def production():
            return configured(lambda path: TOKEN, self.server.token, pinned_submission=True)
        with patch.dict(os.environ, env, clear=True):
            self.server.workspace = production()
            valid = request(route=DIRECTMAIL)[0]
            self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 403'))
            for bad in ('', '127.0.0.1', '10.0.0.2', '8.8.8.8', '8.8.4.4,8.8.4.4'):
                with patch.dict(os.environ, {enabled: 'true', 'DIRECTMAIL_SMTP_IPV4': bad}), self.assertRaises(ValueError):
                    production()
            os.environ['DIRECTMAIL_SMTP_IPV4'] = '1.1.1.1'
            with self.assertRaises(ValueError):
                production()
            os.environ[enabled] = 'true'
            with self.assertRaises(ValueError):
                configured(lambda path: TOKEN, self.server.token, verification_only=True)
            self.server.workspace = production()
            forged = request(route=ALI_SUBMIT)[0].replace(b'alimail-submit', b'directmail-submit')
            self.assertTrue(self.connect(forged).recv(100).startswith(b'HTTP/1.1 403'))
            self.dial.assert_not_called()
            self.dial.side_effect = OSError('offline')
            self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 502'))
            self.dial.assert_called_once_with(DIRECTMAIL, frozenset({'1.1.1.1'}))
            self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 403'))
            remote, client, _ = self.start(DIRECTMAIL, nonce='f' * 48)
            client.sendall(b'AUTH PLAIN fake\r\n')
            self.assertEqual(remote.recv(80), b'')

    def test_reject_alimail_cross_route_peer_headers_and_replay(self):
        self.server.workspace = Workspace(TOKEN, alimail=True)
        valid = request(route=ALI_SMTP)[0]
        self.assertTrue(self.connect(valid, '172.29.253.11').recv(100).startswith(b'HTTP/1.1 403'))
        for modified in (
            valid.replace(b'Host:', b'Target: localhost:993\r\nHost:'),
            valid.replace(b'Host:', b'Transfer-Encoding: chunked\r\nHost:'),
            valid.replace(b'/v1/alimail-smtp', b'/v1/alimail-smtp?host=other'),
            valid.replace(b'alimail-smtp', b'alimail-submit'),
            valid.replace(b'alimail-smtp', b'alimail-imap'),
            request(route=ALI_IMAP, key=self.server.token)[0],
        ):
            self.assertTrue(self.connect(modified).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_not_called()
        self.dial.side_effect = OSError('synthetic')
        self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 502'))
        self.assertTrue(self.connect(valid).recv(100).startswith(b'HTTP/1.1 403'))
        # A nonce is single-use across all routes, even with a correct new MAC.
        self.assertTrue(self.connect(request(route=ALI_IMAP)[0]).recv(100).startswith(b'HTTP/1.1 403'))
        self.dial.assert_called_once_with(ALI_SMTP, None)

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
        self.dial.assert_called_once_with(GMAIL, None)

    def test_alimail_production_pins_and_live_dns_intersection(self):
        with patch.dict(os.environ, PINS, clear=True):
            broker = Workspace(TOKEN, alimail=True, verification_only=True)
            for invalid in ('', '8.8.8.8,', '8.8.8.8/32', '8.8.8.8,8.8.8.8', '10.0.0.2', '168.63.129.16',
                            '2606:4700::1', '239.1.1.1', '8.8.8.8 '):
                with patch.dict(os.environ, ALIMAIL_IMAP_IPV4=invalid), self.assertRaises(ValueError):
                    Workspace(TOKEN, alimail=True, verification_only=True)
        rows = [(10, 1, 6, '', ('2606:4700::1', 443)), (2, 1, 6, '', ('9.9.9.9', 443))]
        with patch('policy.socket.getaddrinfo', return_value=rows), patch('outreach_smtp.socket.socket') as make:
            with self.assertRaises(ValueError):
                open_workspace(ALI_SMTP, broker.pins[ALI_SMTP])
            make.assert_not_called()
            rows.append((2, 1, 6, '', ('8.8.4.4', 443)))
            open_workspace(ALI_SMTP, broker.pins[ALI_SMTP])
            make.return_value.connect.assert_called_once_with(('8.8.4.4', 465))
            rows.reverse()
            open_workspace(ALI_IMAP, broker.pins[ALI_IMAP])
            make.return_value.connect.assert_called_with(('9.9.9.9', 993))
            rows.append((2, 1, 6, '', ('10.1.2.3', 443)))
            with self.assertRaises(ValueError):
                open_workspace(ALI_IMAP, broker.pins[ALI_IMAP])
            self.assertEqual(make.call_count, 2)

    def test_fixed_destination_all_answers_checked(self):
        for route in (GMAIL, ALI_SMTP, ALI_IMAP, ALI_SUBMIT, DIRECTMAIL):
            rows = [(2, 1, 6, '', ('8.8.8.8', 443))]
            with patch('policy.socket.getaddrinfo', return_value=rows) as resolve, patch('outreach_smtp.socket.socket') as make:
                open_workspace(route)
                self.assertEqual(resolve.call_args.args[0], route.host)
                make.return_value.connect.assert_called_once_with(('8.8.8.8', route.port))
                rows.append((2, 1, 6, '', ('127.0.0.1', 443)))
                with self.assertRaises(ValueError):
                    open_workspace(route)
                self.assertEqual(make.call_count, 1)

    def start(self, route=GMAIL, nonce='b' * 48):
        upstream, gmail = socket.socketpair()
        self.addCleanup(upstream.close)
        self.addCleanup(gmail.close)
        gmail.settimeout(2)
        self.dial.side_effect = None
        self.dial.return_value = upstream
        raw, proof = request(route=route, nonce=nonce)
        client = self.connect(raw)
        reader = client.makefile('rb')
        self.addCleanup(reader.close)
        self.assertEqual(reader.readline(), b'HTTP/1.1 101 Switching Protocols\r\n')
        self.assertEqual(reader.readline(), b'Connection: Upgrade\r\n')
        self.assertEqual(reader.readline(), f'Upgrade: {route.upgrade}\r\n'.encode())
        self.assertEqual(reader.readline(), f'X-OKWhip-Proof: {proof}\r\n'.encode())
        self.assertEqual(reader.readline(), b'\r\n')
        if route == GMAIL:
            gmail.sendall(b'220 ready\r\n')
            self.assertEqual(reader.readline(), b'220 ready\r\n')
        return gmail, client, reader

    def test_ali_routes_require_implicit_tls(self):
        for route in (ALI_SMTP, ALI_IMAP, ALI_SUBMIT):
            with self.subTest(route=route.path), patch.dict(os.environ, PINS):
                self.server.workspace = Workspace(TOKEN, alimail=True, verification_only=route != ALI_SUBMIT,
                                                  pinned_submission=route == ALI_SUBMIT)
                remote, client, _ = self.start(route)
                pins = self.server.workspace.pins
                self.dial.assert_called_with(route, pins[route] if pins is not None else None)
                client.sendall(b'AUTH PLAIN fake\r\n')
                self.assertEqual(remote.recv(80), b'')
                remote, client, reader = self.start(route, nonce='c' * 48)
                raw = b'\x16\x03\x01\x00\x04test'
                client.sendall(raw)
                with remote.makefile('rb') as upstream:
                    self.assertEqual(upstream.read(len(raw)), raw)
                remote.sendall(raw)
                self.assertEqual(reader.read(len(raw)), raw)
                client.shutdown(socket.SHUT_RDWR)
                self.assertEqual(remote.recv(80), b'')

    def test_incremental_imap_budget_is_inbound_only(self):
        self.server.workspace = Workspace(TOKEN, alimail=True)
        hello = b'\x16\x03\x01\x00\x04test'
        # Small synthetic limits make it possible to verify the exact point
        # at which the socket closes without writing megabytes to a pipe.
        with patch('outreach_smtp.MAX_STREAM', 16), patch('outreach_smtp.MAX_IMAP_RESPONSE', 64):
            for route, nonce, size in ((ALI_SMTP, 'b', 12), (ALI_IMAP, 'c', 64)):
                remote, client, reader = self.start(route, nonce=nonce * 48)
                client.sendall(hello)
                with remote.makefile('rb') as upstream:
                    self.assertEqual(upstream.read(len(hello)), hello)
                remote.sendall(b'x' * (size + 1))
                self.assertEqual(reader.read(size + 1), b'x' * size)
            remote, client, _ = self.start(ALI_IMAP, nonce='d' * 48)
            client.sendall(hello + b'x' * 13)
            with remote.makefile('rb') as upstream:
                self.assertEqual(upstream.read(len(hello) + 13), hello + b'x' * 12)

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
