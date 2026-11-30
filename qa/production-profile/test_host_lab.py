#!/usr/bin/env python3
"""Network-namespace lab for the production host rules: real kernel, real
neighbour discovery, real PMTU errors. No Docker; the lab stands in for the
production host with the three bridges, a WAN router and a server, and a mock
lean table whose input drops everything from container bridges (it accepts
only lo and WAN ND) and whose output only allows lo and the WAN (the shape
reviewed in lean/host_rules.py).

Needs root, iproute2 and nft; skipped otherwise. Creates and removes only
namespaces named okwlab-*. Never touches the namespace it runs in.
Okwhip modification, 2026-11-30.
"""
import json
import os
import shutil
import subprocess
import sys
import time
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO / "deploy/production"))
sys.path.insert(0, str(REPO / "deploy/production/host"))
import host_rules  # noqa: E402
import state as profile  # noqa: E402

NS = {k: "okwlab-" + k for k in ("host", "broker", "connector", "core", "redis", "stray", "router", "server")}
BR = {"isolated": "br-0123456789ab", "broker-egress": "br-111111111111", "tunnel-egress": "br-222222222222"}
A = profile.default_addresses()
WAN = {"host4": "11.0.0.1", "router4": "11.0.0.2", "host6": "2a01:1::1", "router6": "2a01:1::2",
       "rs4": "12.0.0.1", "server4": "12.0.0.2", "rs6": "2a01:2::1", "server6": "2a01:2::2"}
VALUES = {**A, "RESOLVER_IPV4": "1.1.1.1", "OWNER_ID": "a" * 32,
          "EDGE_IPV4": WAN["server4"], "EDGE_IPV6": WAN["server6"]}
LEAN = """table inet okwlab_lean {
 chain input { type filter hook input priority filter; policy drop;
  iifname "lo" accept
  iifname "eth0" ip6 hoplimit 255 icmpv6 type { nd-neighbor-solicit, nd-neighbor-advert } accept
  iifname "br-*" counter drop
 }
 chain output { type filter hook output priority filter; policy drop;
  oifname { "lo", "eth0" } accept
 }
 chain forward { type filter hook forward priority filter; policy drop;
  counter drop
 }
}
"""
LEAN_NAMES = {"table": "okwlab_lean", "input": "input", "output": "output", "forward": "forward"}
SERVER = """
import socket, sys, threading
def serve(family, addr, port):
    s = socket.socket(family, socket.SOCK_STREAM); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind((addr, port)); s.listen(16)
    while True:
        c, _ = s.accept()
        def drain(c=c):
            n = 0
            while True:
                b = c.recv(65536)
                if not b: break
                n += len(b)
            c.sendall(str(n).encode()); c.close()
        threading.Thread(target=drain, daemon=True).start()
for family, addr in ((socket.AF_INET, sys.argv[1]), (socket.AF_INET6, sys.argv[2])):
    for port in [int(p) for p in sys.argv[3:]]:
        threading.Thread(target=serve, args=(family, addr, port), daemon=True).start()
print("ready", flush=True); threading.Event().wait()
"""
CLIENT = """
import socket, sys
family = socket.AF_INET6 if ":" in sys.argv[1] else socket.AF_INET
size = int(sys.argv[3])
s = socket.create_connection((sys.argv[1], int(sys.argv[2])), timeout=float(sys.argv[4]))
s.sendall(b"x" * size); s.shutdown(socket.SHUT_WR)
got = s.recv(64).decode()
sys.exit(0 if got == str(size) else 3)
"""
# Connect, wait (so the test can clear the host's neighbour cache), then finish:
# the reply needs the host itself to resolve the container again.
SLOW_CLIENT = """
import socket, sys, time
s = socket.create_connection((sys.argv[1], int(sys.argv[2])), timeout=10)
s.sendall(b"x" * 100); print("connected", flush=True); time.sleep(float(sys.argv[3]))
s.shutdown(socket.SHUT_WR); sys.exit(0 if s.recv(64).decode() == "100" else 3)
"""
# A raw neighbour solicitation: argv = ifname dst target hoplimit code.
SOLICIT = """
import socket, sys, ipaddress
ifname, dst, target, hops, code = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), int(sys.argv[5])
s = socket.socket(socket.AF_INET6, socket.SOCK_RAW, socket.IPPROTO_ICMPV6)
s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_MULTICAST_HOPS, hops)
s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_UNICAST_HOPS, hops)
s.setsockopt(socket.SOL_SOCKET, socket.SO_BINDTODEVICE, ifname.encode())
body = bytes([135, code, 0, 0, 0, 0, 0, 0]) + ipaddress.IPv6Address(target).packed
s.sendto(body, (dst, 0, 0, socket.if_nametoindex(ifname)))
"""


def run(ns, *args, check=True, timeout=20, **kw):
    cmd = (["ip", "netns", "exec", NS[ns]] if ns else []) + list(args)
    result = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, **kw)
    if check and result.returncode:
        raise RuntimeError(" ".join(cmd) + ": " + result.stderr)
    return result


def lab_available():
    if (os.geteuid() != 0 or not shutil.which("ip") or not shutil.which("nft")
            or not Path("/proc/sys/net/ipv6/conf/all").is_dir() or not Path("/proc/sys/net/bridge").is_dir()):
        return False
    try:
        run(None, "ip", "netns", "add", "okwlab-probe")
        run(None, "ip", "netns", "del", "okwlab-probe")
        return True
    except Exception:
        return False


def sysctl(ns, key, value):
    run(ns, "sysctl", "-qw", f"{key}={value}")


@unittest.skipUnless(lab_available(), "needs root, iproute2, nft, IPv6, br_netfilter and network namespaces")
class HostLab(unittest.TestCase):
    """Each test builds a fresh lab, so neighbour caches start cold."""

    def setUp(self):
        self.procs = []
        self.teardown_lab()
        for name in NS.values():
            run(None, "ip", "netns", "add", name)
        for ns in NS:
            run(ns, "ip", "link", "set", "lo", "up")
            sysctl(ns, "net.ipv6.conf.all.accept_dad", 0)
            sysctl(ns, "net.ipv6.conf.default.accept_dad", 0)
        for ns in ("host", "router"):
            sysctl(ns, "net.ipv4.ip_forward", 1)
            sysctl(ns, "net.ipv6.conf.all.forwarding", 1)
        for role, bridge in BR.items():
            run("host", "ip", "link", "add", bridge, "type", "bridge")
            run("host", "ip", "link", "set", bridge, "up")
        prefixes = {"isolated": "INTERNAL", "broker-egress": "BROKER_EGRESS", "tunnel-egress": "TUNNEL_EGRESS"}
        for role, prefix in prefixes.items():
            for v, plen in (("4", 24), ("6", 64)):
                run("host", "ip", "addr", "add", f"{A[prefix + '_GATEWAY' + v]}/{plen}", "dev", BR[role])
        self.attach("broker", "broker-egress", A["BROKER_EGRESS_IPV4"], A["BROKER_EGRESS_IPV6"], "BROKER_EGRESS")
        self.attach("connector", "tunnel-egress", A["CONNECTOR_EGRESS_IPV4"], A["CONNECTOR_EGRESS_IPV6"], "TUNNEL_EGRESS")
        self.attach("core", "isolated", A["CORE_IPV4"], A["CORE_IPV6"], None)
        self.attach("redis", "isolated", A["REDIS_IPV4"], A["REDIS_IPV6"], None)
        self.attach("stray", "isolated", "172.29.252.15", "fd2a:7c19:37::15", None)
        # WAN: host eth0 (MTU 1400, so the host itself must send PMTU errors) to router,
        # router to server over a 1300-byte link (so the router sends them too).
        self.veth("host", "eth0", "router", "eth0", 1400, 1500)
        self.veth("router", "srv", "server", "eth0", 1300, 1500)
        for ns, dev, a4, a6 in (("host", "eth0", WAN["host4"], WAN["host6"]), ("router", "eth0", WAN["router4"], WAN["router6"]),
                                ("router", "srv", WAN["rs4"], WAN["rs6"]), ("server", "eth0", WAN["server4"], WAN["server6"])):
            run(ns, "ip", "addr", "add", a4 + "/24", "dev", dev)
            run(ns, "ip", "-6", "addr", "add", a6 + "/64", "dev", dev, "nodad")
        run("host", "ip", "route", "add", "default", "via", WAN["router4"])
        run("host", "ip", "-6", "route", "add", "default", "via", WAN["router6"])
        run("server", "ip", "route", "add", "default", "via", WAN["rs4"])
        run("server", "ip", "-6", "route", "add", "default", "via", WAN["rs6"])
        for prefix in ("BROKER_EGRESS", "TUNNEL_EGRESS"):
            run("router", "ip", "route", "add", A[prefix + "_NET4"], "via", WAN["host4"])
            run("router", "ip", "-6", "route", "add", A[prefix + "_NET6"], "via", WAN["host6"])
        self.server = subprocess.Popen(["ip", "netns", "exec", NS["server"], sys.executable, "-I", "-c", SERVER,
                                        WAN["server4"], WAN["server6"], "443", "7844"], stdout=subprocess.PIPE, text=True)
        self.procs.append(self.server)
        self.assertEqual(self.server.stdout.readline().strip(), "ready")
        for ns, addr6, addr4 in (("redis", A["REDIS_IPV6"], A["REDIS_IPV4"]), ("core", A["CORE_IPV6"], A["CORE_IPV4"])):
            p = subprocess.Popen(["ip", "netns", "exec", NS[ns], sys.executable, "-I", "-c", SERVER, addr4, addr6,
                                  "6379", "443"], stdout=subprocess.PIPE, text=True)
            self.procs.append(p)
            self.assertEqual(p.stdout.readline().strip(), "ready")
        sysctl("host", "net.bridge.bridge-nf-call-iptables", 1)
        sysctl("host", "net.bridge.bridge-nf-call-ip6tables", 1)
        run("host", "nft", "-f", "-", input=LEAN)
        self.flush_neighbours()

    def tearDown(self):
        for p in self.procs:
            p.kill(); p.wait()
        self.teardown_lab()

    def teardown_lab(self):
        listed = run(None, "ip", "netns", "list", check=False).stdout.split()
        for name in NS.values():
            if name in listed:
                run(None, "ip", "netns", "del", name, check=False)

    def veth(self, ns1, dev1, ns2, dev2, mtu1, mtu2):
        run(None, "ip", "link", "add", "okwlab-a", "netns", NS[ns1], "mtu", str(mtu1), "type", "veth",
            "peer", "name", "okwlab-b", "netns", NS[ns2], "mtu", str(mtu2))
        run(ns1, "ip", "link", "set", "okwlab-a", "name", dev1)
        run(ns2, "ip", "link", "set", "okwlab-b", "name", dev2)
        run(ns1, "ip", "link", "set", dev1, "up")
        run(ns2, "ip", "link", "set", dev2, "up")

    def attach(self, ns, role, a4, a6, gateway_prefix):
        port = "v" + ns[:9]
        run(None, "ip", "link", "add", port, "netns", NS["host"], "type", "veth", "peer", "name", "okwlab-c", "netns", NS[ns])
        run("host", "ip", "link", "set", port, "master", BR[role], "up")
        run(ns, "ip", "link", "set", "okwlab-c", "name", "eth0")
        run(ns, "ip", "link", "set", "eth0", "up")
        run(ns, "ip", "addr", "add", a4 + "/24", "dev", "eth0")
        run(ns, "ip", "-6", "addr", "add", a6 + "/64", "dev", "eth0", "nodad")
        if gateway_prefix:
            run(ns, "ip", "route", "add", "default", "via", A[gateway_prefix + "_GATEWAY4"])
            run(ns, "ip", "-6", "route", "add", "default", "via", A[gateway_prefix + "_GATEWAY6"])

    def flush_neighbours(self):
        for ns in NS:
            run(ns, "ip", "-4", "neigh", "flush", "all", check=False)
            run(ns, "ip", "-6", "neigh", "flush", "all", check=False)

    def binding(self):
        def ll(bridge):
            out = json.loads(run("host", "ip", "-j", "-6", "addr", "show", "dev", bridge).stdout)
            return next(a["local"] for i in out for a in i["addr_info"] if a["local"].startswith("fe80"))
        return {**BR, "wan4": "eth0", "wan6": "eth0",
                "link_local": {r: ll(BR[r]) for r in ("broker-egress", "tunnel-egress")}}

    def apply(self, strip=()):
        config = host_rules.configuration(VALUES, self.binding())
        text = host_rules.transaction(config, LEAN_NAMES)
        lines = [l for l in text.splitlines() if not any(s in l for s in strip)]
        run("host", "nft", "-f", "-", input="\n".join(lines) + "\n")

    def connect(self, ns, addr, port, size=64, timeout=4):
        return run(ns, sys.executable, "-I", "-c", CLIENT, addr, str(port), str(size), str(timeout),
                   check=False, timeout=timeout + 10).returncode == 0

    def counters(self):
        out = json.loads(run("host", "nft", "-j", "list", "ruleset").stdout)["nftables"]
        named = {c["counter"]["name"]: c["counter"]["packets"] for c in out
                 if "counter" in c and c["counter"]["table"] == host_rules.TABLE}
        lean = {"input_accept": 0, "input_drop": 0, "output_accept": 0}
        for item in out:
            rule = item.get("rule")
            if not rule or rule["table"] != LEAN_NAMES["table"]:
                continue
            packets = sum(e["counter"]["packets"] for e in rule["expr"] if isinstance(e, dict) and "counter" in e)
            verdict = "accept" if any(isinstance(e, dict) and "accept" in e for e in rule["expr"]) else "drop"
            if rule["chain"] in ("input", "output"):
                key = rule["chain"] + "_" + verdict
                lean[key] = lean.get(key, 0) + packets
        return named, lean

    def solicit(self, ns, target, hops=255, code=0, dst=None):
        dst = dst or host_rules.solicited_node(target)
        run(ns, sys.executable, "-I", "-c", SOLICIT, "eth0", dst, target, str(hops), str(code))
        time.sleep(0.3)

    # --- the High finding, reproduced: forward-only integration breaks IPv6 ---

    def test_forward_only_fails_ipv6_from_cold_cache(self):
        self.apply(strip=("insert rule",))
        self.assertTrue(self.connect("broker", WAN["server4"], 443))
        self.assertFalse(self.connect("broker", WAN["server6"], 443))

    # --- ND lifecycle, cold caches ---

    def test_cold_cache_ipv6_egress_both_roles(self):
        self.apply()
        for ns, port in (("broker", 443), ("connector", 7844)):
            self.flush_neighbours()
            with self.subTest(ns=ns):
                self.assertTrue(self.connect(ns, WAN["server6"], port), "ipv6")
                self.assertTrue(self.connect(ns, WAN["server4"], port), "ipv4")
        named, lean = self.counters()
        self.assertGreater(lean["input_accept"], 0)   # container NS for its gateway, NA to the host
        self.assertGreater(lean["output_accept"], 0)  # host NA and NS on the egress bridges
        # Business traffic to the host is still dropped by lean.
        self.assertFalse(self.connect("broker", A["BROKER_EGRESS_GATEWAY6"], 22, timeout=2))
        self.assertFalse(self.connect("broker", A["BROKER_EGRESS_GATEWAY4"], 22, timeout=2))

    def test_bridge_mac_change_after_load_keeps_ipv6(self):
        """Boot-loaded rules outlive the bridge MAC (and so its link-local)."""
        self.apply()
        before = self.binding()["link_local"]
        for bridge, mac in ((BR["broker-egress"], "02:42:ac:1d:00:99"), (BR["tunnel-egress"], "02:42:ac:1d:00:98")):
            sysctl("host", f"net.ipv6.conf.{bridge}.keep_addr_on_down", 1)
            run("host", "ip", "link", "set", bridge, "down")
            run("host", "ip", "link", "set", bridge, "address", mac)
            run("host", "ip", "-6", "addr", "flush", "dev", bridge, "scope", "link")
            run("host", "ip", "link", "set", bridge, "up")
        time.sleep(1)
        after = self.binding()["link_local"]
        self.assertTrue(all(before[r] != after[r] for r in before), (before, after))
        self.flush_neighbours()
        self.assertTrue(self.connect("broker", WAN["server6"], 443), "ipv6 after bridge MAC change")
        self.assertTrue(self.connect("connector", WAN["server6"], 7844), "ipv6 after bridge MAC change")

    def test_host_initiated_resolution_after_bridge_mac_change(self):
        """A long-lived flow whose reply makes the host solicit the container,
        after the bridge link-local changed (Docker/host restart)."""
        self.apply()
        for bridge, mac in ((BR["broker-egress"], "02:42:ac:1d:00:99"),):
            sysctl("host", f"net.ipv6.conf.{bridge}.keep_addr_on_down", 1)
            run("host", "ip", "link", "set", bridge, "down")
            run("host", "ip", "link", "set", bridge, "address", mac)
            run("host", "ip", "-6", "addr", "flush", "dev", bridge, "scope", "link")
            run("host", "ip", "link", "set", bridge, "up")
        time.sleep(1)
        self.flush_neighbours()
        client = subprocess.Popen(["ip", "netns", "exec", NS["broker"], sys.executable, "-I", "-c", SLOW_CLIENT,
                                   WAN["server6"], "443", "4"], stdout=subprocess.PIPE, text=True)
        self.procs.append(client)
        self.assertEqual(client.stdout.readline().strip(), "connected")
        run("host", "ip", "-6", "neigh", "flush", "dev", BR["broker-egress"])
        self.assertEqual(client.wait(timeout=30), 0, "reply after host-initiated ND")

    def test_crafted_solicitations_only_exact_ones_pass(self):
        self.apply()
        gw = A["BROKER_EGRESS_GATEWAY6"]
        cases = [("broker", gw, 255, 0, None, True),                       # control: exact
                 ("broker", gw, 254, 0, None, False),                      # hop limit
                 ("broker", gw, 255, 1, None, False),                      # code
                 ("broker", "fd2a:7c19:38::99", 255, 0, host_rules.solicited_node(gw), False),  # target not the gateway
                 ("broker", A["TUNNEL_EGRESS_GATEWAY6"], 255, 0, None, False),  # other bridge's gateway
                 ("connector", gw, 255, 0, None, False),                   # wrong bridge for that target
                 ("broker", gw, 255, 0, "ff02::1", False)]                 # destination not solicited-node/target
        for ns, target, hops, code, dst, accepted in cases:
            with self.subTest(ns=ns, target=target, hops=hops, code=code, dst=dst):
                _, before = self.counters()
                self.solicit(ns, target, hops, code, dst)
                _, after = self.counters()
                if accepted:
                    self.assertEqual(after["input_accept"] - before["input_accept"], 1)
                else:
                    self.assertEqual(after["input_accept"], before["input_accept"])
                    self.assertGreaterEqual(after["input_drop"] - before["input_drop"], 1)

    # --- same-bridge ND with bridge-nf-call-ip6tables=1 ---

    def test_same_bridge_nd_exact_pairs(self):
        self.apply(strip=("counter name nd ",))
        self.assertTrue(self.connect("core", A["REDIS_IPV4"], 6379))
        self.assertFalse(self.connect("core", A["REDIS_IPV6"], 6379))  # without same-bridge ND
        self.setUp_again()
        self.apply()
        self.assertTrue(self.connect("core", A["REDIS_IPV6"], 6379))
        self.assertFalse(self.connect("redis", A["CORE_IPV6"], 443, timeout=2))  # not an allowed flow
        before, _ = self.counters()
        self.assertFalse(self.connect("stray", A["CORE_IPV6"], 443, timeout=2))  # not a production endpoint
        after, _ = self.counters()
        self.assertGreater(after["drop_other"], before["drop_other"])
        self.assertGreater(after["nd"], 0)

    def setUp_again(self):
        self.tearDown()
        self.setUp()

    # --- PMTU errors for allowed flows ---

    def test_pmtu_errors_for_allowed_flows(self):
        self.apply()
        for addr in (WAN["server6"], WAN["server4"]):
            with self.subTest(addr=addr):
                self.assertTrue(self.connect("broker", addr, 443, size=200000, timeout=8))
                self.assertTrue(self.connect("connector", addr, 7844, size=200000, timeout=8))
        named, lean = self.counters()
        self.assertGreater(named["icmp_error"], 0)    # router's errors forwarded back
        self.assertGreater(lean["output_accept"], 0)  # host's own errors to the container

    def test_pmtu_black_hole_without_error_rules(self):
        self.apply(strip=("ct state related",))
        self.assertFalse(self.connect("broker", WAN["server6"], 443, size=200000, timeout=6))


if __name__ == "__main__":
    unittest.main(verbosity=2)
