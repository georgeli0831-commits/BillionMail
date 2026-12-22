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
AMANDA = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
OWNER = "BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID"
REVISION = "BILLIONMAIL_OKWHIP_AMANDA_REVISION"
U1 = "BILLIONMAIL_OKWHIP_U1_ENABLED"
PUBLIC_URL = "BILLIONMAIL_OKWHIP_PUBLIC_URL"
AMANDA_ON = {
    ALI: "true", BROKER: "true", **PINS, AMANDA: "true", OWNER: "2718", REVISION: "f" * 40,
    U1: "true", "BILLIONMAIL_OKWHIP_U3_ENABLED": "true", profile.U2_ISSUANCE: "true", "CONSOLE_HOST": "console.okwhipwholesale.com",
    profile.U2_ORIGIN: "https://console.okwhipwholesale.com", PUBLIC_URL: "https://console.okwhipwholesale.com",
}
DM = core_entry.DIRECTMAIL
DM_PIN = "DIRECTMAIL_SMTP_IPV4"
DM_ON = {**AMANDA_ON, DM: "true", DM_PIN: "1.1.1.1"}
MARKERS = (AMANDA.encode("ascii"), OWNER.encode("ascii"), b"mail_amanda_dispatch")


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
        lines = [s for s in self.baseline.splitlines() if s.split("=")[0] not in extra]
        self.env.write_text("\n".join(lines + [f"{k}={v}" for k, v in extra.items()]) + "\n")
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

    def test_directmail_opt_in_and_secret_isolation(self):
        self.provision()
        for override in ({DM: "false"}, {DM_PIN: ""}, {DM_PIN: "8.8.8.8"}, {AMANDA: "false"},
                         {core_entry.AMANDA_TEST: "d" * 64}, {"BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD": "inline"},
                         {core_entry.DM_PASSWORD_FILE: "/override"}, {"DIRECTMAIL_PASSWORD_PATH": "/override"}):
            with self.subTest(override=override), self.assertRaises(ValueError):
                self.configure({**DM_ON, **override})
        values = self.configure(DM_ON)
        binary = self.root / "binary"
        binary.write_bytes(b"\0".join(MARKERS))
        path = self.path / core_entry.DM_SECRET
        args = (self.path, (self.path / "ai-broker-token").read_bytes(), (self.path / "ai-master-key").read_bytes())
        with patch.object(core_entry, "CORE_BINARY", binary):
            with patch.dict(os.environ, values, clear=True), self.assertRaisesRegex(ValueError, "lacks DirectMail"):
                core_entry.configure_alimail(*args)
            binary.write_bytes(b"\0".join((*MARKERS, DM.encode(), core_entry.DM_PASSWORD_FILE.encode(), b"smtpdm.aliyun.com:465")))
            with patch.dict(os.environ, values, clear=True), self.assertRaises(FileNotFoundError):
                core_entry.configure_alimail(*args)
            profile.write_new(path, self.token.read_bytes())
            with patch.dict(os.environ, values, clear=True), self.assertRaisesRegex(ValueError, "independent DirectMail"):
                core_entry.configure_alimail(*args)
            path.write_bytes(b"synthetic-secret")
            path.chmod(0o644)
            with patch.dict(os.environ, values, clear=True), self.assertRaises(ValueError):
                core_entry.configure_alimail(*args)
            path.chmod(0o600)
            with patch.dict(os.environ, values, clear=True):
                core_entry.configure_alimail(*args)
                self.assertEqual(os.environ[core_entry.DM_PASSWORD_FILE], str(path))
                self.assertNotIn(DM_PIN, os.environ)
                self.assertNotIn("synthetic-secret", os.environ.values())

    def test_amanda_scope_is_optional_and_core_only(self):
        key = core_entry.AMANDA_TEST
        self.assertNotIn(key, self.configure(AMANDA_ON))
        self.assertEqual(self.configure({**AMANDA_ON, key:"d"*64})[key], "d"*64)
        for bad in ({**ON,key:"d"*64},{**AMANDA_ON,key:"0"*64},{**AMANDA_ON,key:"not-a-scope"}):
            with self.assertRaises(ValueError):
                self.configure(bad)

    def test_amanda_mode_requires_explicit_owner_reviewed_revision_and_u2(self):
        self.assertEqual(self.configure({**ON, AMANDA: "false"})[AB], cohort(5))
        for key in (OWNER, REVISION):
            with self.assertRaises(ValueError):
                self.configure({**ON, key: AMANDA_ON[key]})
        values = self.configure(AMANDA_ON)
        self.assertNotIn(AB, values)
        self.assertEqual(self.configure({**AMANDA_ON, AB: ""})[AB], "")
        for key in AMANDA_ON:
            with self.subTest(missing=key), self.assertRaises(ValueError):
                self.configure({k: v for k, v in AMANDA_ON.items() if k != key})
        bad = [
            {AB: cohort(5)}, {AB: cohort(10)}, {AB: " "}, {SEND: "true"}, {ALI: "false"}, {BROKER: "false"},
            {AMANDA: "false"}, {AMANDA: "1"}, {"BILLIONMAIL_OKWHIP_U3_ENABLED": "false"}, {U1: "false"}, {profile.U2_ISSUANCE: "false"},
            {"BILLIONMAIL_OKWHIP_BM4_ENABLED": "false"}, {"BILLIONMAIL_MAIL_DELIVERY_ENABLED": "true"},
            {PUBLIC_URL: "https://console.example.org"}, {profile.U2_ORIGIN: "http://console.okwhipwholesale.com"},
            {"CONSOLE_HOST": "console.example.org", PUBLIC_URL: "https://console.example.org",
             profile.U2_ORIGIN: "https://console.example.org"},
            {REVISION: "f" * 39}, {REVISION: "0" * 40}, {REVISION: "latest"},
            *({OWNER: value} for value in ("", "0", "01", "-1", "+7", "1.0", "7 ", "７", str(1 << 63))),
        ]
        for override in bad:
            with self.subTest(override=override):
                with self.assertRaises(ValueError):
                    self.configure({**AMANDA_ON, **override})
                with patch.dict(os.environ, {**values, **override}, clear=True), self.assertRaises(ValueError):
                    core_entry.configure_alimail(self.path, None, None)

    def test_core_rejects_pre_amanda_binary_even_with_matching_revision(self):
        values = self.configure(AMANDA_ON)
        self.provision()
        binary = self.root / "billionmail"
        args = (self.path, (self.path / "ai-broker-token").read_bytes(), (self.path / "ai-master-key").read_bytes())
        with patch.object(core_entry, "CORE_BINARY", binary):
            for missing in MARKERS:
                binary.write_bytes(b"\0".join(marker for marker in MARKERS if marker != missing))
                with self.subTest(missing=missing), patch.dict(os.environ, values, clear=True):
                    with self.assertRaisesRegex(ValueError, "lacks Amanda"):
                        core_entry.configure_alimail(*args)
                    self.assertNotIn(KEY, os.environ)
                    self.assertNotIn(TOKEN, os.environ)
            binary.write_bytes(b"\0".join(MARKERS))
            with patch.dict(os.environ, values, clear=True):
                core_entry.configure_alimail(*args)
                self.assertEqual(os.environ[AMANDA], "true")
                self.assertEqual(os.environ[OWNER], AMANDA_ON[OWNER])
                self.assertNotIn(SEND, os.environ)
                self.assertFalse(set(PINS) & set(os.environ))
                self.assertEqual(os.environ[KEY], self.key.read_text())
                self.assertEqual(os.environ[TOKEN], str(self.token))

    @unittest.skipUnless(shutil.which("docker"), "needs Docker Compose CLI, no engine")
    def test_render_mail_modes_and_refuse_tampering(self):
        for name in ("tunnel-token", "origin-ca.pem"):
            (self.path / name).touch()
        socket_dir = self.root / "mcp"
        socket_dir.mkdir()
        with patch.object(profile, "MCP_SOCKET_DIR", str(socket_dir)):
            dm_secret = self.path / core_entry.DM_SECRET
            profile.write_new(dm_secret, b"synthetic-directmail-secret")
            for extra in ({}, ON, AMANDA_ON, DM_ON):
                if extra and not self.key.exists():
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
                self.assertEqual(services["broker"]["environment"][AMANDA], extra.get(AMANDA, "false"))
                for name, service in services.items():
                    actual = service.get("environment", {})
                    if name != "core":
                        self.assertNotIn(OWNER, actual)
                        self.assertNotIn(REVISION, actual)
                    if name not in ("core", "broker"):
                        self.assertNotIn(AMANDA, actual)
                for key in (AMANDA, OWNER, REVISION, DM):
                    injected = copy.deepcopy(METADATA)
                    injected["Config"]["Env"] = [key + "=" + DM_ON[key]]
                    with self.assertRaises(ValueError):
                        validate.validate(config, values, self.path, lambda image: injected)
                if extra == AMANDA_ON:
                    stale = copy.deepcopy(METADATA)
                    stale["Config"]["Labels"]["org.opencontainers.image.revision"] = "b" * 40
                    with self.assertRaisesRegex(ValueError, "reviewed Amanda revision"):
                        validate.validate(config, values, self.path, lambda image: stale)
                for name in ("broker", "broker-guard"):
                    actual = services[name]["environment"]
                    self.assertEqual(actual[ALI], extra.get(ALI, "false"))
                    self.assertEqual(actual[BROKER], extra.get(BROKER, "false"))
                    self.assertNotIn(AB, actual)
                    for field in PINS:
                        self.assertEqual(actual[field], extra.get(field, ""))
                self.assertNotIn(dm_secret.read_text(), result.stdout)
                self.assertEqual({name for name, service in services.items()
                                  if any(m["source"] == str(dm_secret) for m in service.get("volumes", []))},
                                 {"core"} if extra == DM_ON else set())
                self.assertNotIn(KEY, result.stdout)
                self.assertNotIn(SEND, result.stdout)
                if extra:
                    for file, names in ((self.key, {"core"}), (self.token, {"core", "broker"})):
                        self.assertNotIn(file.read_text(), result.stdout)
                        self.assertEqual({name for name, service in services.items()
                                          if any(m["source"] == str(file) for m in service.get("volumes", []))}, names)
                flip = "false" if extra.get(AMANDA) == "true" else "true"
                for name, override in (("core", {SEND: "true"}), ("broker", {TOKEN: "/override"}),
                                       ("core", {AMANDA: flip}), ("broker", {AMANDA: flip}),
                                       ("broker-guard", {"ALIMAIL_IMAP_IPV4": "8.8.8.8"})):
                    bad = copy.deepcopy(config)
                    bad["services"][name]["environment"].update(override)
                    with self.assertRaises(ValueError):
                        validate.validate(bad, values, self.path, lambda image: METADATA)
                mount = next(m for m in services["broker"]["volumes"] if m["target"] == validate.OUTREACH_TOKEN)
                mount["bind"]["create_host_path"] = True
                with self.assertRaises(ValueError):
                    validate.validate(config, values, self.path, lambda image: METADATA)
