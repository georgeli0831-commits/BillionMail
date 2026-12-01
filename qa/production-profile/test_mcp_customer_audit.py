"""Offline opt-in checks for the customer audit MCP clients. No state file, key, SSH or Docker mutation."""
import importlib.machinery
import importlib.util
import io
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "deploy/production"))
import state  # noqa: E402

loader = importlib.machinery.SourceFileLoader("audit_relay_fixture", str(ROOT / "deploy/production/mcp/okwhip-mcp-relay"))
spec = importlib.util.spec_from_loader(loader.name, loader)
relay = importlib.util.module_from_spec(spec)
loader.exec_module(relay)


class CustomerAuditOptIn(unittest.TestCase):
    def test_flag_defaults_off_and_requires_complete_remote_mode(self):
        remote = {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"}
        state._mcp(remote)
        for value in ("true", "false"):
            state._mcp({**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": value})
        for values in ({"BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": "true"},
                       {**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": "1"},
                       {**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": "true", "BILLIONMAIL_OKWHIP_U1_ENABLED": "false"}):
            with self.subTest(values=values), self.assertRaises(ValueError):
                state._mcp(values)
        self.assertNotIn("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT", state.FIXED)

    def test_execution_flag_needs_the_audit_contract(self):
        remote = {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"}
        state._mcp({**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": "true", "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC": "true"})
        for values in ({**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC": "true"},
                       {**remote, "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT": "true", "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC": "yes"}):
            with self.subTest(values=values), self.assertRaises(ValueError):
                state._mcp(values)
        self.assertNotIn("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC", state.FIXED)

    def test_dedicated_forced_key_client_is_not_taken_from_the_request(self):
        request = json.dumps({"version": 1, "operation": "call", "authorization": "Bearer bmcp_" + "A" * 43, "tool": "customer_audit_overview", "arguments": {}}).encode()
        for client in ("codex-audit", "claude-audit"):
            output, error = io.BytesIO(), io.BytesIO()
            with patch.object(relay, "forward", return_value=b'{"version":1,"status":403,"body":{}}\n') as forward:
                self.assertEqual(relay.main(["relay", client], {"SSH_ORIGINAL_COMMAND": relay.MARKER}, io.BytesIO(request), output, error), 0)
                self.assertEqual(forward.call_args.args[1], client)
        injected = json.loads(request)
        injected["client_id"] = "claude-audit"
        with patch.object(relay, "forward") as forward:
            self.assertEqual(relay.main(["relay", "codex-audit"], {"SSH_ORIGINAL_COMMAND": relay.MARKER}, io.BytesIO(json.dumps(injected).encode()), io.BytesIO(), io.BytesIO()), 64)
            forward.assert_not_called()


if __name__ == "__main__":
    unittest.main()
