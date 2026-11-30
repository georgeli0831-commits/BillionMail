#!/usr/bin/env python3
"""Offline tests of the production host forward policy. No host changes."""
import shutil
import subprocess
import sys
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO / "deploy/production"))
sys.path.insert(0, str(REPO / "deploy/production/host"))
import bind  # noqa: E402
import host_rules  # noqa: E402
import state as profile  # noqa: E402

VALUES = {**profile.default_addresses(), "RESOLVER_IPV4": "1.1.1.1", "OWNER_ID": "a" * 32,
          "EDGE_IPV4": "198.41.192.167,198.41.200.13", "EDGE_IPV6": "2606:4700:a0::1"}
BINDING = {"isolated": "br-0123456789ab", "broker-egress": "br-111111111111",
           "tunnel-egress": "br-222222222222", "wan4": "eth0", "wan6": "eth0",
           "link_local": {"broker-egress": "fe80::42:acff:fe1d:fb01", "tunnel-egress": None}}
LEAN = {"table": "lean", "input": "input", "output": "output", "forward": "forward"}
LEAN_TABLE = """table inet lean {
 chain input { type filter hook input priority filter; policy drop;
  iifname "br-*" drop
 }
 chain output { type filter hook output priority filter; policy drop;
  oifname "lo" accept
 }
 chain forward { type filter hook forward priority filter; policy drop;
 }
}
"""


class HostRuleTests(unittest.TestCase):
    def render(self, **changes):
        return host_rules.rules(host_rules.configuration({**VALUES, **changes}, BINDING))

    @unittest.skipUnless(shutil.which("nft"), "needs nft")
    def test_parses(self):
        for binding in (BINDING, {**BINDING, "wan6": None}):
            text = host_rules.rules(host_rules.configuration(VALUES, binding))
            result = subprocess.run(["nft", "-c", "-f", "-"], input=text, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_every_accept_is_exact(self):
        text = self.render()
        accepts = [l for l in text.splitlines() if l.strip().endswith("accept")]
        self.assertTrue(accepts)
        for line in accepts:
            self.assertIn("iifname", line); self.assertIn("oifname", line)
            if "nd-neighbor" in line:
                self.assertRegex(line, r"ip6 hoplimit 255 icmpv6 type nd-neighbor-(solicit|advert) icmpv6 code 0 icmpv6 taddr \S+ ")
            elif "ct state related" in line:
                self.assertRegex(line, r"ct direction reply ct original ip6? saddr \S+ ct original ip6? daddr .+ "
                                       r"ct original protocol (tcp|udp) ct original proto-dst ")
            else:
                self.assertIn("ct direction", line); self.assertRegex(line, r"(dport|sport) ")
        self.assertNotIn("ct state established accept", text)
        self.assertNotRegex(text, r"ct state \{?\s*(established, )?related\s*\}? (counter )?accept")
        self.assertNotRegex(text, r'iifname "br-0123456789ab" oifname "eth0"')  # internal never reaches WAN
        self.assertIn("policy drop", text)
        self.assertIn("tcp dport { 25, 465, 587, 2525 }", text)

    def transaction(self, binding=BINDING):
        return host_rules.transaction(host_rules.configuration(VALUES, binding), LEAN)

    @unittest.skipUnless(shutil.which("nft"), "needs nft")
    def test_transaction_parses_with_lean(self):
        for binding in (BINDING, {**BINDING, "wan6": None}):
            text = LEAN_TABLE + self.transaction(binding)
            result = subprocess.run(["nft", "-c", "-f", "-"], input=text, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_host_rules_are_control_plane_only(self):
        text = self.transaction()
        inserted = [l for l in text.splitlines() if l.startswith("insert rule")]
        self.assertTrue(inserted)
        for line in inserted:
            body = line.split(" ", 5)[5]
            self.assertRegex(body, r'^(iifname|oifname) "br-(111111111111|222222222222)" ')  # egress bridges only
            self.assertNotRegex(body, r"\b(tcp|udp) (dport|sport)")  # no business traffic to/from the host
            if "nd-neighbor" in body:
                self.assertIn("ip6 hoplimit 255", body); self.assertIn("icmpv6 code 0", body)
                self.assertRegex(body, r"icmpv6 taddr fd2a:7c19:3[89]::(1|13|14) ")
            else:
                self.assertTrue(body.startswith("oifname"))  # only the host's own PMTU errors
                self.assertRegex(body, r"(icmp code frag-needed|icmpv6 type packet-too-big) ct state related ct direction reply ct original")
        self.assertTrue(text.startswith("flush chain inet lean forward\ndelete chain inet lean forward\n"))
        # Gateway resolution on each egress bridge, with the exact solicited-node group.
        self.assertIn('iifname "br-111111111111" ip6 saddr { fd2a:7c19:38::13, fe80::/64 } '
                      'ip6 daddr { ff02::1:ff00:1, fd2a:7c19:38::1 } ip6 hoplimit 255 icmpv6 type nd-neighbor-solicit '
                      'icmpv6 code 0 icmpv6 taddr fd2a:7c19:38::1', text)
        # The host link-local is not pinned (it follows the bridge MAC across restarts):
        # boot-loaded rules must render the same whatever address was bound.
        self.assertNotIn("fe80::42:acff:fe1d:fb01", text)
        other = host_rules.transaction(host_rules.configuration(
            VALUES, {**BINDING, "link_local": {"broker-egress": "fe80::1", "tunnel-egress": "fe80::2"}}), LEAN)
        self.assertEqual(text, other)
        self.assertIn('iifname "br-111111111111" ip6 saddr fd2a:7c19:38::13 ip6 daddr { fd2a:7c19:38::1, fe80::/64 } '
                      'ip6 hoplimit 255 icmpv6 type nd-neighbor-advert icmpv6 code 0 icmpv6 taddr fd2a:7c19:38::13', text)
        # No IPv6 WAN: no ND inserted, IPv4 PMTU only.
        v4 = self.transaction({**BINDING, "wan6": None})
        self.assertNotIn("nd-neighbor", v4.split("table inet")[0])
        self.assertNotIn("packet-too-big", v4.split("table inet")[0])

    def test_fragments_match_rendered_rules(self):
        config = host_rules.configuration(VALUES, BINDING)
        f = host_rules.fragments(config)
        self.assertEqual(host_rules.parts(config), {"counters": f["counters"], "input": f["input_head"],
                                                    "output": f["output_head"], "forward": f["forward"]})
        text = host_rules.rules(config)
        self.assertEqual(f["counters"], list(host_rules.COUNTERS))
        for line in f["forward"]:
            self.assertIn("  " + line + "\n", text)
        tx = host_rules.transaction(config, LEAN)
        self.assertEqual([l for l in tx.splitlines() if l.startswith("insert rule inet lean input ")],
                         ["insert rule inet lean input " + l for l in reversed(f["input_head"])])
        self.assertEqual([l for l in tx.splitlines() if l.startswith("insert rule inet lean output ")],
                         ["insert rule inet lean output " + l for l in reversed(f["output_head"])])

    def test_same_bridge_nd_exact_pairs(self):
        text = self.render()
        nd = [l for l in text.splitlines() if "nd-neighbor" in l]
        self.assertEqual(len(nd), 12)  # 3 pairs x both directions x (NS, NA)
        for line in nd:
            self.assertIn('iifname "br-0123456789ab" oifname "br-0123456789ab"', line)
            self.assertRegex(line, r"taddr fd2a:7c19:37::1[1-4] ")
        self.assertNotIn("taddr fd2a:7c19:37::1 ", text)  # never the internal gateway

    def test_icmp_errors_tied_to_allowed_tuples(self):
        text = self.render()
        errors = [l for l in text.splitlines() if "ct state related" in l]
        self.assertTrue(errors)
        for line in errors:
            self.assertRegex(line, r'iifname "eth0" oifname "br-(111111111111|222222222222)"')
            self.assertNotIn("time-exceeded", line); self.assertNotIn("parameter-problem", line)
        self.assertTrue(any("proto-dst 7844" in l and "198.41.192.167" in l for l in errors))
        self.assertTrue(any("proto-dst 443" in l and "!= {" in l for l in errors))

    @staticmethod
    def error_rules_matching(lines, family, src, dst, l4, port):
        """Typed predicate over the ct-original fields of the ICMP error rules:
        which rules would accept an error about this original flow."""
        import ipaddress, re
        ip = "ip" if family == 4 else "ip6"
        pattern = re.compile(rf"ct original {ip} saddr (\S+) ct original {ip} daddr (!= )?(\{{[^}}]*\}}|\S+) "
                             r"ct original protocol (tcp|udp) ct original proto-dst (\d+) ")
        hits = []
        for line in lines:
            if "ct state related" not in line:
                continue
            m = pattern.search(line)
            if not m:
                continue
            saddr, negate, target, proto, dport = m.groups()
            nets = [ipaddress.ip_network(t.strip()) for t in target.strip("{}").split(",")]
            inside = any(ipaddress.ip_address(dst) in n for n in nets if n.version == family)
            if saddr == src and proto == l4 and int(dport) == port and (inside != bool(negate)):
                hits.append(line)
        return hits

    def test_icmp_errors_only_for_catalogued_flows(self):
        config = host_rules.configuration(VALUES, BINDING)
        f = host_rules.parts(config)
        b4, b6 = VALUES["BROKER_EGRESS_IPV4"], VALUES["BROKER_EGRESS_IPV6"]
        c4, c6 = VALUES["CONNECTOR_EGRESS_IPV4"], VALUES["CONNECTOR_EGRESS_IPV6"]
        allowed = [(4, b4, "93.184.216.34", "tcp", 443), (6, b6, "2606:4700::1111", "tcp", 443),
                   (4, c4, "198.41.192.167", "tcp", 7844), (6, c6, "2606:4700:a0::1", "tcp", 7844),
                   (4, b4, "1.1.1.1", "udp", 53), (4, b4, "1.1.1.1", "tcp", 53),
                   (4, c4, "1.1.1.1", "udp", 53), (4, c4, "1.1.1.1", "tcp", 53)]
        forbidden = [(4, c4, "198.41.192.99", "tcp", 7844),   # connector, non-edge 7844
                     (6, c6, "2606:4700:a0::99", "tcp", 7844),
                     (4, b4, "8.8.8.8", "udp", 53),           # wrong resolver
                     (4, c4, "8.8.8.8", "tcp", 53),
                     (4, b4, "10.0.0.5", "tcp", 443),         # broker to private 443
                     (6, b6, "fd00::5", "tcp", 443),
                     (6, b6, "2606:4700:4700::1111", "udp", 53),  # IPv6 DNS is not a flow
                     (6, c6, "2606:4700:4700::1111", "tcp", 53),
                     (4, b4, "198.41.192.167", "tcp", 7844),  # broker is not the connector
                     (4, c4, "93.184.216.34", "tcp", 443),    # connector is not the broker
                     (4, b4, "93.184.216.34", "udp", 443),    # wrong protocol
                     (4, c4, "198.41.192.167", "udp", 7844),
                     (4, VALUES["CORE_IPV4"], "93.184.216.34", "tcp", 443)]  # not an egress address
        for chain in ("output", "forward"):
            lines = f[chain]
            for case in allowed:
                with self.subTest(chain=chain, allowed=case):
                    self.assertEqual(len(self.error_rules_matching(lines, *case)), 1)
            for case in forbidden:
                with self.subTest(chain=chain, forbidden=case):
                    self.assertEqual(self.error_rules_matching(lines, *case), [])
        # Every error rule binds the full original tuple.
        for line in f["output"] + f["forward"]:
            if "ct state related" in line:
                self.assertRegex(line, r"ct original ip6? saddr \S+ ct original ip6? daddr ")

    def test_link_local_and_lean_names_validated(self):
        for ll in ("fe80:1::1", "fd00::1", "1.2.3.4"):
            with self.subTest(ll=ll), self.assertRaises(ValueError):
                host_rules.configuration(VALUES, {**BINDING, "link_local": {"broker-egress": ll}})
        for lean in ({**LEAN, "table": "lean; flush ruleset"}, {**LEAN, "input": ""},
                     {**LEAN, "table": host_rules.TABLE}):
            with self.subTest(lean=lean), self.assertRaises(ValueError):
                host_rules.transaction(host_rules.configuration(VALUES, BINDING), lean)
        self.assertEqual(host_rules.solicited_node("fd2a:7c19:38::13"), "ff02::1:ff00:13")
        self.assertEqual(host_rules.solicited_node("fe80::42:acff:fe1d:fb01"), "ff02::1:ff1d:fb01")
        gw = VALUES["BROKER_EGRESS_GATEWAY6"]
        addrs = [{"addr_info": [{"local": gw}, {"local": "fe80::1"}]}]
        self.assertEqual(bind.bridge_addresses(addrs, gw), "fe80::1")
        self.assertIsNone(bind.bridge_addresses([{"addr_info": [{"local": gw}]}], gw))
        for bad in ([{"addr_info": [{"local": "fe80::1"}]}], [{"addr_info": [{"local": gw}, {"local": "fe80::1"}, {"local": "fe80::2"}]}]):
            with self.assertRaises(ValueError):
                bind.bridge_addresses(bad, gw)

    def test_connector_only_edge_7844_and_dns(self):
        text = self.render()
        tunnel = [l for l in text.splitlines() if '"br-222222222222" oifname "eth0"' in l]
        self.assertTrue(tunnel)
        self.assertTrue(all("dport 7844" in l or "dport 53" in l for l in tunnel))
        self.assertTrue(all("198.41" in l or "2606:4700" in l or "1.1.1.1" in l for l in tunnel))

    def test_refusals(self):
        for binding in ({**BINDING, "isolated": "docker0"}, {**BINDING, "tunnel-egress": BINDING["isolated"]},
                        {**BINDING, "wan4": BINDING["broker-egress"]}, {**BINDING, "wan4": "lo"},
                        {**BINDING, "wan4": "eth0; drop"}):
            with self.subTest(binding=binding), self.assertRaises(ValueError):
                host_rules.configuration(VALUES, binding)
        for change in ({"EDGE_IPV4": "0.0.0.0/0"}, {"EDGE_IPV4": ""}, {"RESOLVER_IPV4": "resolver"}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.render(**change)

    def test_bind_requires_owned_exact_networks(self):
        def network(role):
            prefix = bind.NETWORKS[role]
            return {"Id": {"isolated": "0123456789ab", "broker-egress": "1" * 12, "tunnel-egress": "2" * 12}[role] + "f" * 52,
                    "Driver": "bridge", "Internal": role == "isolated", "EnableIPv6": True, "Options": {},
                    "Labels": {profile.OWNER_LABEL: "a" * 32, profile.PROFILE_LABEL: profile.PROFILE,
                               "com.docker.compose.network": role},
                    "IPAM": {"Config": [{"Subnet": VALUES[prefix + "_NET" + v], "Gateway": VALUES[prefix + "_GATEWAY" + v]} for v in "46"]}}
        good = {r: network(r) for r in bind.NETWORKS}
        self.assertEqual(bind.bridges(VALUES, lambda n: good[n.split("_", 1)[1]]),
                         {k: BINDING[k] for k in bind.NETWORKS})
        for mutate in (lambda d: d["Labels"].update({profile.OWNER_LABEL: "b" * 32}),
                       lambda d: d.update(Options={"com.docker.network.bridge.name": "br0"}),
                       lambda d: d.update(Internal=False), lambda d: d["IPAM"]["Config"].pop()):
            bad = {r: network(r) for r in bind.NETWORKS}
            mutate(bad["isolated"])
            with self.assertRaises(ValueError):
                bind.bridges(VALUES, lambda n: bad[n.split("_", 1)[1]])
        self.assertEqual(bind.wan([{"dst": "default", "dev": "eth0"}]), "eth0")
        with self.assertRaises(ValueError):
            bind.wan([{"dst": "default", "dev": "eth0"}, {"dst": "default", "dev": "eth1"}])


if __name__ == "__main__":
    unittest.main(verbosity=2)
