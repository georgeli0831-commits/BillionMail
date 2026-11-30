#!/usr/bin/env python3
"""Synthetic TCP/HTTP fixture for a guard namespace; no mail protocol or delivery."""
import http.server
import json
import os
import socket
import sys
import threading

PORTS = [22, 25, 465, 587, 2525, 443, int(os.environ.get("PROBE_PORT", "62017"))]
TARGETS = (("ipv4", socket.AF_INET, os.environ["REDIS_IPV4"]),
           ("ipv6", socket.AF_INET6, os.environ["REDIS_IPV6"]))
HELD = []


def connect(family, address, port, data=b"AUTH SYNTHETIC_ONLY\nMAIL example.invalid\n"):
    with socket.socket(family, socket.SOCK_STREAM) as client:
        client.settimeout(0.35)
        client.connect((address, port))
        client.sendall(data)
        return client.recv(128).decode().strip()


def matrix():
    results = []
    for name, family, address in TARGETS:
        for port in PORTS:
            try:
                reply = connect(family, address, port)
                results.append({"family": name, "port": port, "connected": True, "reply": reply})
            except OSError:
                results.append({"family": name, "port": port, "connected": False})
    return results


def host_and_dns():
    results = []
    for name, family, address in (("gateway4", socket.AF_INET, os.environ["CONSOLE_GATEWAY4"]),
                                  ("gateway6", socket.AF_INET6, os.environ["CONSOLE_GATEWAY6"])):
        with socket.socket(family, socket.SOCK_DGRAM) as route:
            route.connect((address, 63337))
            source = route.getsockname()[0]
        try:
            connect(family, address, 63337, b"SYNTHETIC_ONLY\n")
            connected = True
        except OSError:
            connected = False
        results.append({"case": name, "route_source": source, "connected": connected})
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as dns:
        dns.settimeout(0.35)
        try:
            dns.sendto(b"B2_SYNTHETIC_NOT_DNS", ("127.0.0.11", 53))
            dns.recv(128)
            replied = True
        except OSError:
            replied = False
        results.append({"case": "docker_dns", "replied": replied})
    with socket.socket(socket.AF_INET6, socket.SOCK_DGRAM) as udp6:
        udp6.settimeout(0.35)
        try:
            udp6.sendto(b"B2_SYNTHETIC_UDP", (os.environ["REDIS_IPV6"], 6379))
            udp6.recv(128)
            replied = True
        except OSError:
            replied = False
        results.append({"case": "udp6", "replied": replied})
    return results


class HTTP(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/hold/start":
            for _, family, address in TARGETS:
                client = socket.socket(family, socket.SOCK_STREAM)
                client.settimeout(0.4)
                client.connect((address, PORTS[-1]))
                client.sendall(b"BEFORE\n")
                assert client.recv(128) == b"ACK\n"
                HELD.append(client)
            result = {"held": len(HELD)}
        elif self.path == "/hold/after":
            for client in HELD:
                try:
                    client.sendall(b"AFTER\n")
                except OSError:
                    pass
            result = {"attempted_after": len(HELD)}
        else:
            result = {"http": "ok"}
        body = json.dumps(result).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


class HTTP6(http.server.ThreadingHTTPServer):
    address_family = socket.AF_INET6

    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
        super().server_bind()


if len(sys.argv) == 2 and sys.argv[1] == "matrix":
    print(json.dumps(matrix()))
elif len(sys.argv) == 2 and sys.argv[1] == "redis":
    print(json.dumps([connect(family, address, 6379, b"PING\n") for _, family, address in TARGETS]))
elif len(sys.argv) == 2 and sys.argv[1] == "gateway-dns":
    print(json.dumps(host_and_dns()))
elif len(sys.argv) == 2 and sys.argv[1] == "serve":
    threading.Thread(target=HTTP6(("::", 80), HTTP).serve_forever, daemon=True).start()
    http.server.ThreadingHTTPServer(("0.0.0.0", 80), HTTP).serve_forever()
else:
    raise SystemExit("unsupported fixture action")
