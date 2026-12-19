"""Validate AliMail setup offline using temporary state and a disconnected Compose CLI."""
import base64
import copy
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from test_profile import METADATA, make_state, profile, validate
import core_entry

ALI = "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED"
BROKER = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"
SEND = "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED"
KEY = "BILLIONMAIL_OKWHIP_OUTREACH_KEY"
TOKEN = "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE"
AB = "OKWHIP_AB_TEST_RECIPIENTS"
PINS = {"ALIMAIL_SMTP_IPV4": "8.8.8.8,8.8.4.4", "ALIMAIL_IMAP_IPV4": "9.9.9.9"}


def cohort(size):
    return ",".join(f"test{i}@example.org" for i in range(size))


ON = {ALI: "true", BROKER: "true", **PINS, AB: cohort(5)}


class AliMailProfileTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.path = make_state(self.root)
        self.env = self.path / "runtime.env"
        self.baseline = self.env.read_text()
        self.key, self.token = self.path / "outreach-key", self.path / "outreach-broker-token"

    def configure(self, extra):
        self.env.write_text(self.baseline + "".join(f"{k}={v}\n" for k, v in extra.items()))
        return profile.load(self.path, check_owner_files=False)[0]

    def provision(self):
        profile.write_new(self.key, base64.b64encode(os.urandom(32)))
        profile.write_new(self.token, os.urandom(32).hex().encode())

    def test_default_keeps_private_cohort_and_requires_no_new_files(self):
        for extra in ({}, {AB: cohort(5)}, {AB: cohort(10)}, {ALI: "false", BROKER: "false"}):
            with self.subTest(extra=extra):
                values = self.configure(extra)
                self.assertEqual(values.get(AB), extra.get(AB))
                self.assertFalse(profile.alimail_targets(values))
                self.assertFalse(self.key.exists() or self.token.exists())
                with patch.dict(os.environ, values, clear=True):
                    core_entry.configure_alimail(self.path, None, None)
                    self.assertNotIn(KEY, os.environ)
                    self.assertNotIn(TOKEN, os.environ)

    def test_incomplete_config_delivery_or_secret_injection_refused(self):
        self.assertEqual(self.configure(ON)[AB], cohort(5))
        for bad in ({ALI: "false"}, {BROKER: "false"}, {"ALIMAIL_SMTP_IPV4": "10.0.0.1"},
                    {"ALIMAIL_IMAP_IPV4": ""}, {AB: ""}, {AB: cohort(10)}, {AB: cohort(4) + ",test0@example.org"},
                    {SEND: "true"}, {KEY: "inline"}, {TOKEN: "/override"}, {"OUTREACH_KEY_PATH": "/override"}):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                self.configure({**ON, **bad})
        for missing in ON:
            with self.subTest(missing=missing), self.assertRaises(ValueError):
                self.configure({k: v for k, v in ON.items() if k != missing})

    def test_private_independent_key_and_token(self):
        with self.assertRaises(FileNotFoundError):
            profile.alimail_files(self.path)
        self.provision()
        profile.alimail_files(self.path)
        for path in (self.key, self.token):
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                profile.alimail_files(self.path)
            path.chmod(0o600)
        for path, bad in ((self.key, self.key.read_bytes() + b"\n"),
                          (self.key, base64.b64encode(bytes(32))),
                          (self.key, base64.b64encode((self.path / "ai-master-key").read_bytes())),
                          (self.key, base64.b64encode(bytes.fromhex(self.token.read_text()))),
                          (self.token, b"0" * 64), (self.token, b"x" * 64),
                          (self.token, (self.path / "ai-broker-token").read_bytes())):
            old = path.read_bytes()
            path.write_bytes(bad)
            with self.assertRaises(ValueError):
                profile.alimail_files(self.path)
            path.write_bytes(old)
        self.key.rename(self.root / "moved")
        self.key.symlink_to(self.root / "moved")
        with self.assertRaises(ValueError):
            profile.alimail_files(self.path)

    def test_core_only_consumes_file_secrets_and_keeps_delivery_off(self):
        self.provision()
        args = (self.path, (self.path / "ai-broker-token").read_bytes(), (self.path / "ai-master-key").read_bytes())
        with patch.dict(os.environ, self.configure(ON), clear=True):
            core_entry.configure_alimail(*args)
            self.assertEqual(os.environ[KEY], self.key.read_text())
            self.assertEqual(os.environ[TOKEN], str(self.token))
            self.assertFalse(set(PINS) & set(os.environ))
            self.assertEqual(os.environ[AB], cohort(5))
            self.assertNotIn(SEND, os.environ)
            self.assertEqual(os.environ["BILLIONMAIL_MAIL_DELIVERY_ENABLED"], "false")
        for override in ({SEND: "true"}, {KEY: "inline"}, {TOKEN: "override"}, {BROKER: "false"}, {AB: ""}):
            with patch.dict(os.environ, {**ON, **override}, clear=True), self.assertRaises(ValueError):
                core_entry.configure_alimail(*args)

    @unittest.skipUnless(shutil.which("docker"), "needs Docker Compose CLI, no engine")
    def test_render_both_modes_and_refuse_tampering(self):
        for name in ("tunnel-token", "origin-ca.pem"):
            (self.path / name).touch()
        socket_dir = self.root / "mcp"
        socket_dir.mkdir()
        with patch.object(profile, "MCP_SOCKET_DIR", str(socket_dir)):
            for extra in ({}, ON):
                if extra:
                    self.provision()
                values = self.configure(extra)
                env = {"PATH": os.environ["PATH"], "HOME": str(Path.home()), **validate.compose_env(values, self.path),
                       "DOCKER_HOST": "unix:///fixture/never-connect.sock"}
                result = subprocess.run(validate.base_command(self.path) + ["config", "--format", "json"],
                                        env=env, capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stderr)
                config = json.loads(result.stdout)
                validate.validate(config, values, self.path, lambda image: METADATA)
                services = config["services"]
                for name in ("broker", "broker-guard"):
                    actual = services[name]["environment"]
                    self.assertEqual(actual[ALI], extra.get(ALI, "false"))
                    self.assertEqual(actual[BROKER], extra.get(BROKER, "false"))
                    self.assertNotIn(AB, actual)
                    for field in PINS:
                        self.assertEqual(actual[field], extra.get(field, ""))
                self.assertNotIn(KEY, result.stdout)
                self.assertNotIn(SEND, result.stdout)
                if extra:
                    for file, names in ((self.key, {"core"}), (self.token, {"core", "broker"})):
                        self.assertNotIn(file.read_text(), result.stdout)
                        self.assertEqual({name for name, service in services.items()
                                          if any(m["source"] == str(file) for m in service.get("volumes", []))}, names)
                for name, override in (("core", {SEND: "true"}), ("broker", {TOKEN: "/override"}),
                                       ("broker-guard", {"ALIMAIL_IMAP_IPV4": "8.8.8.8"})):
                    bad = copy.deepcopy(config)
                    bad["services"][name]["environment"].update(override)
                    with self.assertRaises(ValueError):
                        validate.validate(bad, values, self.path, lambda image: METADATA)
                mount = next(m for m in services["broker"]["volumes"] if m["target"] == validate.OUTREACH_TOKEN)
                mount["bind"]["create_host_path"] = True
                with self.assertRaises(ValueError):
                    validate.validate(config, values, self.path, lambda image: METADATA)
