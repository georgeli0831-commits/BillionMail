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
           "tunnel-egress": "br-222222222222", "wan4": "eth0", "wan6": "eth0"}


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
            self.assertIn("ct direction", line); self.assertRegex(line, r"(dport|sport) ")
        self.assertNotIn("ct state established accept", text)
        self.assertNotRegex(text, r'iifname "br-0123456789ab" oifname "eth0"')  # internal never reaches WAN
        self.assertIn("policy drop", text)
        self.assertIn("tcp dport { 25, 465, 587, 2525 }", text)

    def test_connector_only_edge_7844_and_dns(self):
        text = self.render()
        tunnel = [l for l in text.splitlines() if '"br-222222222222" oifname "eth0"' in l]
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
