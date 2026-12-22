"""AliMail reachability policy. Rendering and mocked startup only."""
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

from test_host_rules import BINDING, LEAN, LEAN_TABLE, VALUES, host_rules
import rules

REPO = Path(__file__).resolve().parents[2]
ALI = "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED"
BROKER = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"
AMANDA = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
PINS = {"ALIMAIL_SMTP_IPV4": "8.8.8.8,8.8.4.4", "ALIMAIL_IMAP_IPV4": "9.9.9.9"}
ON = {**VALUES, ALI: "true", BROKER: "true", **PINS}
PAIRS = [(465, "{ 8.8.8.8, 8.8.4.4 }"), (993, "{ 9.9.9.9 }")]


def render(values, role="broker"):
    return rules.rules(rules.configuration(values, role), {"internal": "eth0", "egress": "eth1"})


class AliMailEgressTests(unittest.TestCase):
    def test_default_off_and_other_roles_unchanged(self):
        off = {**VALUES, ALI: "false", BROKER: "false", "ALIMAIL_SMTP_IPV4": "", "ALIMAIL_IMAP_IPV4": ""}
        self.assertEqual(render(VALUES), render(off))
        self.assertEqual(host_rules.parts(host_rules.configuration(VALUES, BINDING)),
                         host_rules.parts(host_rules.configuration(off, BINDING)))
        for role in ("core", "connector"):
            self.assertEqual(render(ON, role), render(VALUES, role))
        for text in (render(VALUES), render(ON, "core"), render(ON, "connector"),
                     host_rules.rules(host_rules.configuration(VALUES, BINDING))):
            self.assertNotIn("alimail", text)
            self.assertNotRegex(text, r"tcp [ds]port (465|993) ")

    def test_partial_opt_in_and_bad_targets_refused_at_both_layers(self):
        invalid = [{ALI: "false"}, {BROKER: "false"}, {ALI: "1"}, {BROKER: "TRUE"},
                   {ALI: "false", BROKER: "false"}]
        for field in PINS:
            for value in ("", "8.8.8.8,", "8.8.8.8,8.8.8.8", "8.8.8.8/32", "8.8.8.0/24",
                          "8.8.8.8; accept", "8.8.8.8\n", "10.1.2.3", "127.0.0.1", "169.254.169.254",
                          "168.63.129.16", "239.0.1.1", "2606:4700::1", "smtp.qiye.aliyun.com",
                          ",".join("8.8.4." + str(i) for i in range(17))):
                invalid.append({field: value})
        for changes in invalid:
            with self.subTest(changes=changes):
                with self.assertRaises(ValueError):
                    render({**ON, **changes})
                with self.assertRaises(ValueError):
                    host_rules.configuration({**ON, **changes}, BINDING)

    def test_directmail_is_an_additional_broker_only_smtp_pin(self):
        dm = "BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED"
        pin = "DIRECTMAIL_SMTP_IPV4"
        enabled = {**ON, dm: "true", pin: "1.1.1.1"}
        for change in ({dm: "false"}, {ALI: "false"}, {pin: ""}, {pin: "8.8.8.8"},
                       {pin: "10.0.0.1"}, {pin: "1.1.1.1/32"}, {pin: "1.1.1.1,1.1.1.1"}):
            with self.assertRaises(ValueError):
                render({**enabled, **change})
            with self.assertRaises(ValueError):
                host_rules.configuration({**enabled, **change}, BINDING)
        for role in ("core", "connector"):
            self.assertEqual(render(enabled, role), render(ON, role))
        for lines in (render(enabled), host_rules.rules(host_rules.configuration(enabled, BINDING))):
            self.assertIn("ip daddr { 8.8.8.8, 8.8.4.4, 1.1.1.1 } tcp dport 465", lines)
            self.assertIn("ip daddr { 9.9.9.9 } tcp dport 993", lines)

    def test_pinned_addresses_do_not_cross_ports_or_bridges(self):
        guard = render(ON)
        parts = host_rules.parts(host_rules.configuration(ON, BINDING))
        self.assertEqual(guard, render({**ON, AMANDA: "true"}))
        self.assertEqual(parts, host_rules.parts(host_rules.configuration({**ON, AMANDA: "true"}, BINDING)))
        forward = parts["forward"]
        self.assertIn("broker_alimail", parts["counters"])
        self.assertEqual(guard.count("counter name alimail_"), 4)
        self.assertEqual(sum("counter name broker_alimail" in x for x in forward), 4)
        src = ON["BROKER_EGRESS_IPV4"]
        drop = next(i for i, line in enumerate(forward) if "drop_smtp drop" in line)
        for port, ips in PAIRS:
            dest = f"ip saddr {src} ip daddr {ips} tcp dport {port} ct state {{ new, established }} ct direction original"
            back = f"ip saddr {ips} ip daddr {src} tcp sport {port} ct state established ct direction reply"
            self.assertIn(f'oifname "eth1" {dest} counter name alimail_out accept', guard)
            self.assertIn(f'iifname "eth1" {back} counter name alimail_reply accept', guard)
            bridge = BINDING["broker-egress"]
            self.assertIn(f'iifname "{bridge}" oifname "eth0" {dest} counter name broker_alimail accept', forward[:drop])
            self.assertIn(f'iifname "eth0" oifname "{bridge}" {back} counter name broker_alimail accept', forward[:drop])
            for chain in ("output", "forward"):
                errors = [line for line in parts[chain] if f"proto-dst {port} " in line]
                self.assertEqual(len(errors), 1)
                self.assertIn(f"ct original ip saddr {src} ct original ip daddr {ips} ct original protocol tcp", errors[0])
        self.assertFalse(any("alimail" in x for x in parts["input"] + parts["output"]))
        for line in guard.splitlines() + forward:
            if "alimail" in line:
                self.assertNotIn("ip6", line)
                self.assertNotIn("!=", line)
                self.assertNotIn("udp", line)
        self.assertNotRegex(guard, r"dport (25|587|2525) ")

    @unittest.skipUnless(shutil.which("nft"), "needs nft")
    def test_guard_and_host_transaction_parse(self):
        for text in (render(ON), LEAN_TABLE + host_rules.transaction(host_rules.configuration(ON, BINDING), LEAN)):
            result = subprocess.run(["nft", "-c", "-f", "-"], input=text, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_production_entry_only_registers_submission_by_explicit_opt_in(self):
        # Never listen or touch any real state, credentials or namespaces.
        with patch.object(sys, "path", sys.path.copy()), patch.dict(sys.modules):
            sys.path.insert(0, str(REPO / "deploy/local-ai/broker"))
            sys.path.insert(0, str(REPO / "deploy/production"))
            import server
            check = Mock()
            sys.modules["attest"] = SimpleNamespace(guard=check)
            main = runpy.run_path(str(REPO / "deploy/production/broker_entry.py"))["main"]
            env = {**ON, "BILLIONMAIL_AI_BROKER_CORE_IPS": ON["CORE_IPV4"] + "," + ON["CORE_IPV6"],
                   "BILLIONMAIL_AI_PROVIDER_CATALOG": "fixture", "BILLIONMAIL_AI_BROKER_TOKEN_FILE": "main",
                   "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE": "separate"}
            for extra in ({ALI: "false", BROKER: "false"}, {ALI: "false"}, {BROKER: "false"}, {},
                          {AMANDA: "false"}, {AMANDA: "true"}, {AMANDA: "1"},
                          {AMANDA: "true", ALI: "false"}, {AMANDA: "true", BROKER: "false"},
                          {AMANDA: "true", "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED": "true"}):
                api = SimpleNamespace(serve_forever=Mock())
                enabled = extra.get(ALI, "true") == "true" and extra.get(BROKER, "true") == "true"
                submit = extra.get(AMANDA) == "true"
                with self.subTest(extra=extra), patch.dict(os.environ, {**env, **extra}, clear=True), \
                        patch.object(server, "BrokerServer") as make_server, \
                        patch.object(Path, "read_text", return_value="{}"), \
                        patch.object(server, "secret", side_effect={"main": "a" * 64, "separate": "b" * 64}.get):
                    make_server.return_value.__enter__.return_value = api
                    if ((submit and not enabled) or extra.get(AMANDA) == "1" or
                            "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED" in extra):
                        with self.assertRaises(ValueError):
                            main()
                        api.serve_forever.assert_not_called()
                        continue
                    main()
                    check.assert_called_with("broker")
                    api.serve_forever.assert_called_once_with()
                    if enabled:
                        expected = {"/v1/alimail-smtp", "/v1/alimail-imap"}
                        if submit:
                            expected.add("/v1/alimail-submit")
                            route = api.workspace.routes["/v1/alimail-submit"]
                            self.assertEqual((route.upgrade, route.host, route.port),
                                             ("okwhip-alimail-submit-v1", "smtp.qiye.aliyun.com", 465))
                            self.assertIs(api.workspace.pins[route], api.workspace.pins[api.workspace.routes["/v1/alimail-smtp"]])
                        self.assertEqual(set(api.workspace.routes), expected)
                        self.assertEqual({route.port: set(pins) for route, pins in api.workspace.pins.items()},
                                         {465: {"8.8.8.8", "8.8.4.4"}, 993: {"9.9.9.9"}})
                    else:
                        self.assertFalse(hasattr(api, "workspace"))


if __name__ == "__main__":
    unittest.main()
