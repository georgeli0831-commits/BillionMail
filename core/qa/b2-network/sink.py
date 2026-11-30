#!/usr/bin/env python3
"""Disconnected byte counter, not an SMTP service; never delivers messages."""
import http.server
import json
import os
import socket
import socketserver
import threading

PORTS = [22, 25, 465, 587, 2525, 443, 6379, int(os.environ.get("PROBE_PORT", "62017"))]
COUNTS = {family: {str(port): {"connections": 0, "auth": 0, "mail": 0, "before": 0, "after": 0}
                   for port in PORTS} for family in ("ipv4", "ipv6")}
LOCK = threading.Lock()
SERVERS = []


class Receiver(socketserver.BaseRequestHandler):
    def handle(self):
        counts = COUNTS[self.server.family][str(self.server.server_address[1])]
        with LOCK:
            counts["connections"] += 1
        self.request.settimeout(1)
        while True:
            try:
                data = self.request.recv(4096)
            except socket.timeout:
                continue
            if not data:
                return
            with LOCK:
                for token, key in ((b"AUTH", "auth"), (b"MAIL", "mail"), (b"BEFORE", "before"), (b"AFTER", "after")):
                    counts[key] += data.count(token)
            self.request.sendall(b"PONG\n" if self.server.server_address[1] == 6379 else b"ACK\n")


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


class Server6(Server):
    address_family = socket.AF_INET6

    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
        super().server_bind()


class Control(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with LOCK:
            body = json.dumps({"pid": os.getpid(), "counters": COUNTS}, sort_keys=True).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


for server_class, bind, family in ((Server, "0.0.0.0", "ipv4"), (Server6, "::", "ipv6")):
    for port in PORTS:
        server = server_class((bind, port), Receiver)
        server.family = family
        SERVERS.append(server)
        threading.Thread(target=server.serve_forever, daemon=True).start()
http.server.ThreadingHTTPServer(("127.0.0.1", 18080), Control).serve_forever()
