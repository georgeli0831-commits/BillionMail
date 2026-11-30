"""Synthetic fixed DoH transport and hostile response tests; no external I/O."""
import io
import http.client
import json
import socket
import ssl
import unittest
from unittest.mock import Mock, patch

import public_dns as dns

HOST = 'api.example.org'


def answer(kind=1, address='8.8.8.8'):
    return {'Status': 0, 'TC': False, 'Question': [{'name': HOST + '.', 'type': kind}],
            'Answer': [] if address is None else [{'name': HOST + '.', 'type': kind, 'TTL': 60, 'data': address}]}


class Response:
    def __init__(self, body, status=200, headers=None):
        raw = json.dumps(body).encode() if isinstance(body, dict) else body
        self.stream = io.BytesIO(raw)
        self.status = status
        self.headers = {'Content-Type': 'application/dns-json', 'Content-Length': str(len(raw))}
        if headers:
            self.headers.update(headers)
        self.closed = False

    def getheader(self, key, default=None):
        return self.headers.get(key, default)

    def read1(self, limit):
        return self.stream.read(limit)

    def close(self):
        self.closed = True

    def isclosed(self):
        return self.closed


class Connection:
    def __init__(self, response):
        self.sock = Mock()
        self.response = response
        self.requests = []
        self.closed = False

    def connect(self):
        pass

    def request(self, *args, **kwargs):
        self.requests.append((args, kwargs))

    def getresponse(self):
        return self.response

    def close(self):
        self.closed = True


class DoHTests(unittest.TestCase):
    def test_real_http_response_connection_close_content_length_chunked_and_eof(self):
        body = json.dumps(answer()).encode()
        for framing in ('length', 'chunked', 'eof'):
            with self.subTest(framing=framing):
                client, peer = socket.socketpair()
                connection = http.client.HTTPConnection('synthetic.invalid', 443)
                connection.connect = lambda: setattr(connection, 'sock', client)
                headers = b'HTTP/1.1 200 OK\r\nContent-Type: application/dns-json\r\nConnection: close\r\n'
                if framing == 'length':
                    wire = headers + b'Content-Length: ' + str(len(body)).encode() + b'\r\n\r\n' + body
                elif framing == 'chunked':
                    wire = headers + b'Transfer-Encoding: chunked\r\n\r\n' + format(len(body), 'x').encode() + b'\r\n' + body + b'\r\n0\r\n\r\n'
                else:
                    wire = headers + b'\r\n' + body
                peer.sendall(wire)
                peer.shutdown(socket.SHUT_WR)
                deadline = dns._Deadline()
                try:
                    with patch.object(dns, '_PinnedDoH', return_value=connection):
                        result = dns._query(HOST, 1, deadline)
                    self.assertEqual(result, ['8.8.8.8'])
                    self.assertIsNone(connection.sock)
                    self.assertEqual(client.fileno(), -1)
                finally:
                    deadline.close();connection.close();client.close();peer.close()

    def test_real_http_response_truncated_content_length_remains_failure(self):
        body = json.dumps(answer()).encode()
        client, peer = socket.socketpair()
        connection = http.client.HTTPConnection('synthetic.invalid', 443)
        connection.connect = lambda: setattr(connection, 'sock', client)
        peer.sendall(b'HTTP/1.1 200 OK\r\nContent-Type: application/dns-json\r\nConnection: close\r\nContent-Length: ' + str(len(body) + 10).encode() + b'\r\n\r\n' + body)
        peer.shutdown(socket.SHUT_WR)
        deadline = dns._Deadline()
        try:
            with patch.object(dns, '_PinnedDoH', return_value=connection), self.assertRaises(ValueError):
                dns._query(HOST, 1, deadline)
        finally:
            deadline.close();connection.close();client.close();peer.close()

    def resolve(self, first, second=None):
        connections = [Connection(first), Connection(second or Response(answer(28, None)))]
        with patch.object(dns, '_PinnedDoH', side_effect=connections):
            result = dns.resolve_doh(HOST)
        for connection in connections:
            self.assertTrue(connection.closed and connection.response.closed)
        return result, connections

    def test_both_families_complete_authenticated_only_by_tls_no_credentials(self):
        result, connections = self.resolve(Response(answer()), Response(answer(28, '2606:4700:4700::1111')))
        self.assertEqual(result, ['8.8.8.8', '2606:4700:4700::1111'])
        for connection, kind in zip(connections, ('A', 'AAAA')):
            args, kwargs = connection.requests[0]
            self.assertEqual(args, ('GET', '/dns-query?name=api.example.org&type=' + kind))
            self.assertEqual(kwargs['headers'], {'Host': 'cloudflare-dns.com', 'Accept': 'application/dns-json', 'Connection': 'close'})
            self.assertEqual(connection.auto_open, 0)

    def test_no_aaaa_noerror_and_missing_answer_are_valid(self):
        empty = answer(28, None)
        del empty['Answer']
        result, unused = self.resolve(Response(answer()), Response(empty))
        self.assertEqual(result, ['8.8.8.8'])

    def test_private_addresses_are_not_silently_filtered_before_policy(self):
        result, unused = self.resolve(Response(answer(address='127.0.0.1')), Response(answer(28, '::1')))
        self.assertEqual(result, ['127.0.0.1', '::1'])

    def test_valid_cname_chain_and_address(self):
        value = answer()
        value['Answer'][0]['name'] = 'edge.example.org.'
        value['Answer'].insert(0, {'name': HOST, 'type': 5, 'TTL': 30, 'data': 'edge.example.org.'})
        result, unused = self.resolve(Response(value))
        self.assertEqual(result, ['8.8.8.8'])

    def test_answer_schema_question_status_types_and_cname_fail_closed(self):
        cases = []
        for field, invalid in [('Status', 3), ('Status', True), ('TC', True), ('TC', 1), ('Question', []), ('Answer', None), ('Answer', {})]:
            value = answer();value[field] = invalid;cases.append(value)
        for field, invalid in [('name', 'other.example.org'), ('type', 28), ('type', True)]:
            value = answer();value['Question'][0][field] = invalid;cases.append(value)
        for field, invalid in [('name', 'other.example.org'), ('type', 5), ('type', 16), ('type', True), ('TTL', -1), ('TTL', True), ('data', 'not-an-IP'), ('data', '::1'), ('data', 'fe80::1%en0')]:
            value = answer();value['Answer'][0][field] = invalid;cases.append(value)
        value = answer();value['Answer'][0]['extra'] = True;cases.append(value)
        value = answer();value['Answer'] *= 33;cases.append(value)
        value = answer();value['Answer'].insert(0, {'name': HOST, 'type': 5, 'TTL': 30, 'data': HOST});cases.append(value)
        for index, value in enumerate(cases):
            with self.subTest(index=index), self.assertRaises((ValueError, OSError)):
                self.resolve(Response(value))

    def test_http_redirect_content_type_compression_limits_and_truncation(self):
        for status, headers in [(302, {}), (401, {}), (200, {'Content-Type': 'text/html'}),
                                (200, {'Content-Encoding': 'gzip'}), (200, {'Content-Length': '65537'}),
                                (200, {'Content-Length': '-1'}), (200, {'Content-Length': '1'})]:
            with self.subTest(status=status, headers=headers), self.assertRaises(ValueError):
                self.resolve(Response(answer(), status, headers))
        with self.assertRaises(ValueError):
            self.resolve(Response(b'x' * 65537, headers={'Content-Length': '65537'}))
        oversized = Response(b'x' * 65537)
        del oversized.headers['Content-Length']
        with self.assertRaises(ValueError):
            self.resolve(oversized)

    def test_invalid_json_duplicate_keys_no_results_and_second_family_failure(self):
        for raw in (b'not json', b'{"Status":0,"Status":3}', b'{"Status":NaN}', b'\xff'):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                self.resolve(Response(raw))
        with self.assertRaises(ValueError):
            self.resolve(Response(answer(1, None)), Response(answer(28, None)))
        second = answer(28, None);second['Status'] = 3
        with self.assertRaises(ValueError):
            self.resolve(Response(answer()), Response(second))

    def test_invalid_host_never_constructs_a_connection(self):
        for host in ('127.0.0.1', '::1', '-bad.example.org', 'bad..example.org', 'bad\r\n.example.org', 'localhost', 'x' * 64 + '.org'):
            with self.subTest(host=host), patch.object(dns, '_PinnedDoH') as factory, self.assertRaises(ValueError):
                dns.resolve_doh(host)
            factory.assert_not_called()

    def test_tls_failure_sends_no_http_and_does_not_fall_back(self):
        connection = Connection(Response(answer()))
        connection.connect = Mock(side_effect=ssl.SSLCertVerificationError('synthetic trust failure'))
        with patch.object(dns, '_PinnedDoH', return_value=connection) as factory, self.assertRaises(ssl.SSLCertVerificationError):
            dns.resolve_doh(HOST)
        self.assertEqual(connection.requests, [])
        self.assertTrue(connection.closed)
        self.assertEqual(factory.call_count, 1)

    def test_total_deadline_shared_by_both_queries(self):
        clock = [0.0]
        deadlines = []
        def query(host, kind, deadline):
            deadlines.append(deadline)
            clock[0] += 1.6
            return ['8.8.8.8'] if kind == 1 else []
        with patch.object(dns.time, 'monotonic', side_effect=lambda: clock[0]), patch.object(dns, '_query', side_effect=query), self.assertRaises(TimeoutError):
            dns.resolve_doh(HOST)
        self.assertEqual(len(deadlines), 2)
        self.assertIs(deadlines[0], deadlines[1])

    def test_deadline_interrupts_active_header_body_or_handshake_socket(self):
        deadline = dns._Deadline()
        connection_socket = Mock()
        try:
            deadline.attach(connection_socket)
            deadline.expire()
            connection_socket.shutdown.assert_called_once_with(socket.SHUT_RDWR)
            with self.assertRaises(TimeoutError):
                deadline.remaining()
        finally:
            deadline.close()

    def test_pinned_socket_tls_identity_no_os_dns_or_proxy(self):
        deadline = dns._Deadline()
        connection = dns._PinnedDoH(deadline)
        try:
            self.assertTrue(connection._context.check_hostname)
            self.assertEqual(connection._context.verify_mode, ssl.CERT_REQUIRED)
            self.assertGreaterEqual(connection._context.minimum_version, ssl.TLSVersion.TLSv1_2)
            raw, wrapped = Mock(), Mock()
            context = Mock();context.wrap_socket.return_value = wrapped
            connection._context = context
            with patch.object(dns.socket, 'socket', return_value=raw) as factory, patch.object(dns.socket, 'getaddrinfo', side_effect=AssertionError('OS DNS forbidden')):
                connection.connect()
            factory.assert_called_once_with(socket.AF_INET, socket.SOCK_STREAM)
            raw.connect.assert_called_once_with(('1.1.1.1', 443))
            context.wrap_socket.assert_called_once_with(raw, server_hostname='cloudflare-dns.com', do_handshake_on_connect=False)
            wrapped.do_handshake.assert_called_once()
        finally:
            connection.close();deadline.close()


if __name__ == '__main__':
    unittest.main()
