"""Offline acquisition opt-in checks. Only synthetic temporary state; no real keys, SSH or Docker."""
import importlib.machinery
import importlib.util
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "deploy/production"))
import state  # noqa: E402
from test_profile import make_state  # noqa: E402

loader = importlib.machinery.SourceFileLoader("acquire_relay_fixture", str(ROOT / "deploy/production/mcp/okwhip-mcp-relay"))
spec = importlib.util.spec_from_loader(loader.name, loader)
relay = importlib.util.module_from_spec(spec)
loader.exec_module(relay)


class AcquisitionOptIn(unittest.TestCase):
    def test_flag_defaults_off_and_requires_complete_remote_mode(self):
        remote = {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"}
        state._mcp(remote)
        for value in ("true", "false"):
            state._mcp({**remote, "BILLIONMAIL_OKWHIP_MCP_ACQUISITION": value})
        for values in ({"BILLIONMAIL_OKWHIP_MCP_ACQUISITION": "true"},
                       {**remote, "BILLIONMAIL_OKWHIP_MCP_ACQUISITION": "1"},
                       {**remote, "BILLIONMAIL_OKWHIP_MCP_ACQUISITION": "true", "BILLIONMAIL_OKWHIP_U1_ENABLED": "false"}):
            with self.subTest(values=values), self.assertRaises(ValueError):
                state._mcp(values)
        self.assertNotIn("BILLIONMAIL_OKWHIP_MCP_ACQUISITION", state.FIXED)

    def test_dedicated_forced_key_client_is_not_taken_from_the_request(self):
        request = json.dumps({"version": 1, "operation": "call", "authorization": "Bearer bmcp_" + "A" * 43, "tool": "sourcing_search_start", "arguments": {}}).encode()
        for client in ("codex-acquire", "claude-acquire"):
            output, error = io.BytesIO(), io.BytesIO()
            with patch.object(relay, "forward", return_value=b'{"version":1,"status":403,"body":{}}\n') as forward:
                self.assertEqual(relay.main(["relay", client], {"SSH_ORIGINAL_COMMAND": relay.MARKER}, io.BytesIO(request), output, error), 0)
                self.assertEqual(forward.call_args.args[1], client)
        injected = json.loads(request)
        injected["client_id"] = "claude-acquire"
        with patch.object(relay, "forward") as forward:
            self.assertEqual(relay.main(["relay", "codex-acquire"], {"SSH_ORIGINAL_COMMAND": relay.MARKER}, io.BytesIO(json.dumps(injected).encode()), io.BytesIO(), io.BytesIO()), 64)
            forward.assert_not_called()


class AcquisitionSearchBudget(unittest.TestCase):
    KEY = "BILLIONMAIL_OKWHIP_MCP_SEARCH_DAILY_LIMIT"
    REMOTE = {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly",
              "BILLIONMAIL_OKWHIP_U1_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_ACQUISITION": "true"}

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = make_state(Path(temp.name).resolve())

    def rewrite(self, changes):
        env = self.path / "runtime.env"
        lines = [line for line in env.read_text().splitlines() if line.partition("=")[0] not in changes]
        env.write_text("\n".join(lines + [key + "=" + value for key, value in changes.items()]) + "\n")

    def test_omitted_budget_stays_unconfigured_and_does_not_enable_mcp(self):
        values, _ = state.load(self.path, check_owner_files=False)
        self.assertNotIn(self.KEY, values)
        self.assertNotIn(self.KEY, set(state.FIXED) | state.REQUIRED)
        self.assertEqual(values["BILLIONMAIL_OKWHIP_MCP_ENABLED"], "false")
        self.rewrite({self.KEY: "2"})
        values, _ = state.load(self.path, check_owner_files=False)
        self.assertEqual(values[self.KEY], "2")
        self.assertEqual(values["BILLIONMAIL_OKWHIP_MCP_ENABLED"], "false")

    def test_explicit_daily_search_budget_roundtrips(self):
        self.rewrite(self.REMOTE)
        for value in ("1", "2", "100"):
            with self.subTest(value=value):
                self.rewrite({self.KEY: value})
                values, _ = state.load(self.path, check_owner_files=False)
                self.assertEqual(values[self.KEY], value)
                self.assertEqual(values["BILLIONMAIL_MAIL_DELIVERY_ENABLED"], "false")
                self.assertEqual(values["BILLIONMAIL_OKWHIP_MCP_MODE"], "remote-readonly")

    def test_noncanonical_or_out_of_range_budget_refused(self):
        self.rewrite(self.REMOTE)
        for value in ("", "0", "101", "-1", "01", "+1", "1.0", "true", " 2", "2 ", "1e1"):
            with self.subTest(value=value):
                self.rewrite({self.KEY: value})
                with self.assertRaises(ValueError):
                    state.load(self.path, check_owner_files=False)

    def test_budget_does_not_allow_other_runtime_keys_or_smtp(self):
        self.rewrite({**self.REMOTE, self.KEY: "2"})
        env = self.path / "runtime.env"
        original = env.read_text()
        for changes in ({self.KEY + "_EXTRA": "2"}, {"BILLIONMAIL_OKWHIP_MCP_AGENT_PORT": "1234"},
                        {"BILLIONMAIL_MAIL_DELIVERY_ENABLED": "true"}):
            with self.subTest(changes=changes):
                env.write_text(original)
                self.rewrite(changes)
                with self.assertRaises(ValueError):
                    state.load(self.path, check_owner_files=False)


if __name__ == "__main__":
    unittest.main()
