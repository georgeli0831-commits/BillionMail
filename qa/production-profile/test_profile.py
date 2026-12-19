#!/usr/bin/env python3
"""Offline tests for deploy/production. No Docker engine, Cloudflare or host changes.

The real compose.yaml is rendered with `docker compose config` against an
unreachable engine, then mutated; every bypass must be refused.
Okwhip modification, 2026-11-30.
"""
import copy
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO / "deploy/production"))
sys.path.insert(0, str(REPO / "deploy/production/guard"))
import check_remote  # noqa: E402
import rules  # noqa: E402
import state as profile  # noqa: E402
import validate  # noqa: E402

DIGEST = "@sha256:" + "a" * 64
HOST = "console.example.com"
FILLED = {"BROKER_IMAGE": "billionmail-core" + DIGEST, "GUARD_IMAGE": "okwhip-console-guard" + DIGEST,
          "PG_IMAGE": "postgres" + DIGEST, "REDIS_IMAGE": "redis" + DIGEST,
          "CLOUDFLARED_IMAGE": "cloudflare/cloudflared" + DIGEST, "RESOLVER_IPV4": "1.1.1.1",
          "EDGE_IPV4": "198.41.192.0/24,198.41.200.0/24"}
METADATA = {"Os": "linux", "Architecture": "amd64", "Config": {"User": "nonroot", "Labels": {
    "org.okwhip.console-guard.policy": "console-v1", "org.okwhip.local-ai.profile": "local-ai-v1",
    "org.okwhip.core.trusted-proxy": "v1", "org.opencontainers.image.revision": "f" * 40}}}


def make_state(root, extra=None):
    path = root / "state"
    profile.init(path, "billionmail-core" + DIGEST, HOST)
    env = path / "runtime.env"
    overrides = {**FILLED, **(extra or {})}
    lines = [line for line in env.read_text().splitlines() if line.split("=")[0] not in overrides]
    lines += [k + "=" + v for k, v in overrides.items()]
    env.write_text("\n".join(lines) + "\n")
    return path


def place_owner_files(path, ca, cert, key):
    (path / "tunnel-token").write_text("synthetic-not-a-token\n")
    os.chmod(path / "tunnel-token", 0o400)
    os.chown(path / "tunnel-token", profile.CLOUDFLARED_UID, profile.CLOUDFLARED_UID)
    shutil.copy(ca, path / "origin-ca.pem")
    os.chmod(path / "origin-ca.pem", 0o444)
    shutil.copy(cert, path / "origin-tls" / "cert.pem")
    os.chmod(path / "origin-tls" / "cert.pem", 0o444)
    shutil.copy(key, path / "origin-tls" / "key.pem")
    os.chmod(path / "origin-tls" / "key.pem", 0o600)


def openssl_pki(directory, host):
    def run(*args):
        subprocess.run(["openssl", *args], cwd=directory, check=True, capture_output=True)
    run("req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "ca.key",
        "-out", "ca.pem", "-days", "2", "-subj", "/CN=synthetic origin CA")
    run("req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "key.pem",
        "-out", "req.csr", "-subj", "/CN=" + host)
    Path(directory, "ext").write_text("subjectAltName=DNS:" + host + "\n")
    run("x509", "-req", "-in", "req.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial",
        "-out", "cert.pem", "-days", "1", "-extfile", "ext")
    return [Path(directory, x) for x in ("ca.pem", "cert.pem", "key.pem")]


class UnsubscribeStateTests(unittest.TestCase):
    def configured(self, changes=None):
        with tempfile.TemporaryDirectory() as directory:
            path = make_state(Path(directory).resolve(), changes)
            return profile.load(path, check_owner_files=False)[0]

    def test_new_and_existing_state_default_off(self):
        self.assertEqual(self.configured()[profile.U2_ISSUANCE], "false")
        with tempfile.TemporaryDirectory() as directory:
            path = make_state(Path(directory).resolve())
            env = path / "runtime.env"
            env.write_text("\n".join(line for line in env.read_text().splitlines()
                                     if not line.startswith(profile.U2_ISSUANCE + "=")) + "\n")
            values, _ = profile.load(path, check_owner_files=False)
            self.assertNotIn(profile.U2_ISSUANCE, values)

    def test_enabled_and_disabled_state_can_keep_the_trusted_origin(self):
        for enabled in ("true", "false"):
            with self.subTest(enabled=enabled):
                values = self.configured({
                    profile.U2_ISSUANCE: enabled,
                    profile.U2_ORIGIN: "https://" + HOST,
                    "BILLIONMAIL_OKWHIP_U1_ENABLED": "true",
                })
                self.assertEqual(values[profile.U2_ORIGIN], values["BILLIONMAIL_OKWHIP_PUBLIC_URL"])
                self.assertEqual(values["BILLIONMAIL_MAIL_DELIVERY_ENABLED"], "false")

    def test_unsafe_or_incomplete_u2_state_is_refused(self):
        enabled = {
            profile.U2_ISSUANCE: "true",
            profile.U2_ORIGIN: "https://" + HOST,
            "BILLIONMAIL_OKWHIP_U1_ENABLED": "true",
        }
        invalid = [
            {profile.U2_ISSUANCE: "1"},
            {profile.U2_ORIGIN: ""},
            {"BILLIONMAIL_OKWHIP_U1_ENABLED": "false"},
            {"BILLIONMAIL_OKWHIP_BM4_ENABLED": "false"},
            {profile.U2_ORIGIN: "https://other.example.com"},
            {profile.U2_ORIGIN: "http://" + HOST},
            {profile.U2_ORIGIN: "https://" + HOST + ":443"},
            {profile.U2_ORIGIN: "https://" + HOST + "/unsubscribe"},
            {profile.U2_ORIGIN: "https://" + HOST + "?token=example"},
            {profile.U2_ORIGIN: "https://" + HOST + "#example"},
            {profile.U2_ISSUANCE: "false", profile.U2_ORIGIN: "https://other.example.com"},
        ]
        for changes in invalid:
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.configured({**enabled, **changes})


class Fixture(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.pki = self.root / "pki"
        self.pki.mkdir()
        self.ca, self.cert, self.key = openssl_pki(self.pki, HOST)
        self.path = make_state(self.root)
        place_owner_files(self.path, self.ca, self.cert, self.key)
        self.values, self.subnets = profile.load(self.path)
        # The host's /run/okwhip-mcp is replaced by a synthetic directory.
        self.socket_dir = self.root / "okwhip-mcp"
        self.socket_dir.mkdir()
        original = profile.MCP_SOCKET_DIR
        profile.MCP_SOCKET_DIR = str(self.socket_dir)
        self.addCleanup(setattr, profile, "MCP_SOCKET_DIR", original)


@unittest.skipUnless(shutil.which("openssl") and os.geteuid() == 0, "needs openssl and root to chown the synthetic token")
class StateTests(Fixture):
    def rewrite(self, key, value):
        env = self.path / "runtime.env"
        lines = [line for line in env.read_text().splitlines() if line.split("=")[0] != key]
        if value is not None:
            lines.append(key + "=" + value)
        env.write_text("\n".join(lines) + "\n")

    def test_generated_state_loads(self):
        self.assertEqual(self.values["BILLIONMAIL_OKWHIP_PUBLIC_URL"], "https://" + HOST)
        self.assertEqual(self.values["BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS"], "172.29.252.14,fd2a:7c19:37::14")
        self.assertEqual(self.values["BILLIONMAIL_MAIL_DELIVERY_ENABLED"], "false")
        self.assertEqual(self.values["BILLIONMAIL_MAIL_HTTPS_PERMITTED"], "true")
        self.assertEqual(self.values["BILLIONMAIL_OKWHIP_DEPLOY_PROFILE"], "production-v1")
        self.assertEqual(self.values["BILLIONMAIL_OKWHIP_BM4_ENABLED"], "true")

    def test_unsafe_values_refused(self):
        cases = [("BILLIONMAIL_MAIL_DELIVERY_ENABLED", "true"), ("BILLIONMAIL_MAIL_HTTPS_PERMITTED", "yes"), ("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true"),
                 ("BILLIONMAIL_OKWHIP_PUBLIC_URL", "http://" + HOST), ("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://other.example.com"),
                 ("BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS", "172.29.252.0/24"), ("BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS", "172.29.252.14"),
                 ("CORE_IPV4", "172.29.252.40"), ("BROKER_EGRESS_NET4", "10.0.0.0/24"), ("CLOUDFLARED_IMAGE", "cloudflare/cloudflared:latest"),
                 ("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "123456789-abcdefghijk.apps.googleusercontent.com"),
                 ("BILLIONMAIL_OKWHIP_ACCESS_AUD", "a" * 64), ("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT", "8090"),
                 ("HTTPS_PROXY", "http://proxy.invalid"), ("BILLIONMAIL_AI_BROKER_URL", "http://1.2.3.4:8088"),
                 ("BILLIONMAIL_OKWHIP_U1_ENABLED", "yes"), ("RESOLVER_IPV4", "REPLACE_WITH_REVIEWED_RESOLVER"),
                 ("ADMIN_PASSWORD", "anything"), ("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false"),
                 ("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", ""), ("BILLIONMAIL_OKWHIP_ADMIN_PASSWORD_FILE", "/tmp/pw")]
        original = (self.path / "runtime.env").read_text()
        for key, value in cases:
            with self.subTest(key=key, value=value):
                self.rewrite(key, value)
                with self.assertRaises(ValueError):
                    profile.load(self.path)
                (self.path / "runtime.env").write_text(original)

    def test_mcp_only_remote_read_only(self):
        original = (self.path / "runtime.env").read_text()
        refused = [
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true"},
            {"BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly"},
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly"},  # U1 missing
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "local", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"},
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "yes", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"},
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "false", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly"},
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_AGENT_PORT": "18951"},
            {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_PUBLIC_HOST": "mcp.example.com"},
        ]
        for change in refused:
            with self.subTest(change=change):
                for key, value in change.items():
                    self.rewrite(key, value)
                with self.assertRaises(ValueError):
                    profile.load(self.path)
                (self.path / "runtime.env").write_text(original)
        for key, value in {"BILLIONMAIL_OKWHIP_MCP_ENABLED": "true", "BILLIONMAIL_OKWHIP_MCP_MODE": "remote-readonly", "BILLIONMAIL_OKWHIP_U1_ENABLED": "true"}.items():
            self.rewrite(key, value)
        values, _ = profile.load(self.path)
        self.assertEqual(values["BILLIONMAIL_OKWHIP_MCP_MODE"], "remote-readonly")
        (self.path / "runtime.env").write_text(original)
        self.rewrite("BILLIONMAIL_OKWHIP_MCP_ENABLED", None)
        profile.load(self.path)  # absent means off

    def test_mcp_socket_directory(self):
        import grp
        group = next(g for g in grp.getgrall() if g.gr_gid != 0)
        original = profile.MCP_GROUP
        profile.MCP_GROUP = group.gr_name
        self.addCleanup(setattr, profile, "MCP_GROUP", original)
        directory = self.socket_dir
        os.chown(directory, 0, group.gr_gid)
        os.chmod(directory, 0o2750)
        validate.mcp_socket_dir(directory)
        validate.mcp_socket_dir()  # the patched default
        for owner, gid, mode in ((0, group.gr_gid, 0o750), (0, group.gr_gid, 0o2770), (0, group.gr_gid, 0o2755), (0, 0, 0o2750), (1234, group.gr_gid, 0o2750), (0, group.gr_gid, 0o3750)):
            with self.subTest(owner=owner, gid=gid, mode=oct(mode)):
                os.chown(directory, owner, gid)
                os.chmod(directory, mode)
                with self.assertRaises(ValueError):
                    validate.mcp_socket_dir(directory)
        os.chown(directory, 0, group.gr_gid)
        os.chmod(directory, 0o2750)
        link = self.root / "linked"
        link.symlink_to(directory)
        with self.assertRaises(ValueError):
            validate.mcp_socket_dir(link)
        with self.assertRaises(ValueError):
            validate.mcp_socket_dir(self.root / "missing")
        profile.MCP_GROUP = "okwhip-mcp-group-that-does-not-exist"
        with self.assertRaises(ValueError):
            validate.mcp_socket_dir(directory)

    def test_complete_sign_in_configuration_accepted(self):
        self.rewrite("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "123456789-abcdefghijk.apps.googleusercontent.com")
        self.rewrite("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", profile.SSO_SECRET_FILE)
        self.rewrite("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", "team.cloudflareaccess.com")
        self.rewrite("BILLIONMAIL_OKWHIP_ACCESS_AUD", "b" * 64)
        values, _ = profile.load(self.path)
        with self.assertRaises(ValueError):
            validate.sso_files(values, self.path)  # secret file not placed yet

    def test_owner_file_modes_enforced(self):
        os.chown(self.path / "tunnel-token", 0, 0)
        with self.assertRaises(ValueError):
            profile.load(self.path)
        os.chown(self.path / "tunnel-token", profile.CLOUDFLARED_UID, profile.CLOUDFLARED_UID)
        os.chmod(self.path / "origin-tls" / "key.pem", 0o644)
        with self.assertRaises(ValueError):
            profile.load(self.path)

    def test_admin_password_is_an_owner_file(self):
        self.assertNotIn("ADMIN_PASSWORD", (self.path / "runtime.env").read_text().replace("ADMIN_PASSWORD_FILE", ""))
        admin = self.path / "admin" / "initial-password"
        admin.write_bytes(b"synthetic pass with = $ \" ' # and spaces\n")
        os.chmod(admin, 0o600)
        profile.load(self.path)  # any owner format is accepted; only mode and size are checked
        os.chmod(admin, 0o644)
        with self.assertRaises(ValueError):
            profile.load(self.path)
        os.chmod(admin, 0o600)
        admin.write_bytes(b"")
        with self.assertRaises(ValueError):
            profile.load(self.path)

    def test_origin_handshake(self):
        validate.origin_handshake(self.path, HOST)
        with self.assertRaises(ValueError):
            validate.origin_handshake(self.path, "other.example.com")
        other = self.root / "other"
        other.mkdir()
        foreign_ca, _, _ = openssl_pki(other, HOST)
        os.chmod(self.path / "origin-ca.pem", 0o644)
        shutil.copy(foreign_ca, self.path / "origin-ca.pem")
        with self.assertRaises(ValueError):
            validate.origin_handshake(self.path, HOST)


@unittest.skipUnless(shutil.which("openssl") and shutil.which("docker") and os.geteuid() == 0, "needs openssl, docker CLI and root")
class ComposeTests(Fixture):
    def setUp(self):
        super().setUp()
        env = {"PATH": os.environ["PATH"], "HOME": str(Path.home()), **validate.compose_env(self.values, self.path),
               "DOCKER_HOST": "unix:///fixture/never-connect.sock"}
        result = subprocess.run(validate.base_command(self.path) + ["config", "--format", "json"], env=env,
                                capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.config = json.loads(result.stdout)

    def check(self, config, metadata=None):
        validate.validate(config, self.values, self.path, lambda image: copy.deepcopy(metadata or METADATA))

    def test_fixed_composition_valid(self):
        self.check(self.config)

    def test_bypasses_refused(self):
        s = "services"
        cases = [
            lambda c: c[s]["core"].update(ports=[{"target": 443, "published": "443"}]),
            lambda c: c[s]["cloudflared"].update(ports=[{"target": 20241, "published": "20241", "host_ip": "127.0.0.1"}]),
            lambda c: c[s]["core"].update(network_mode="host"),
            lambda c: c[s]["core"].update(network_mode="service:broker-guard"),
            lambda c: c[s]["cloudflared"].update(network_mode="service:core-guard"),
            lambda c: c[s]["broker"].update(network_mode="service:connector-guard"),
            lambda c: c[s]["core-guard"]["networks"].update({"broker-egress": {}}),
            lambda c: c[s]["redis"]["networks"].update({"tunnel-egress": {}}),
            lambda c: c["networks"]["isolated"].update(internal=False),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_MAIL_DELIVERY_ENABLED="true"),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_U2_ENABLED="true"),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN="https://other.example.com"),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_MCP_ENABLED="true"),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS="0.0.0.0"),
            lambda c: c[s]["core"]["environment"].update(HTTPS_PROXY="http://proxy.invalid"),
            lambda c: c[s]["core"].update(cap_add=["NET_ADMIN"]),
            lambda c: c[s]["cloudflared"].update(user="0:0"),
            lambda c: c[s]["cloudflared"].update(command=["tunnel", "--no-autoupdate", "run", "--token", "x"]),
            lambda c: c[s]["cloudflared"].update(command=validate.CLOUDFLARED_COMMAND[:3] + ["quic"] + validate.CLOUDFLARED_COMMAND[4:]),
            lambda c: c[s]["cloudflared"].update(environment={"TUNNEL_TOKEN": "x"}),
            lambda c: c[s]["cloudflared"]["volumes"].append({"type": "bind", "source": "/var/run/docker.sock", "target": "/var/run/docker.sock", "read_only": True}),
            lambda c: c[s]["broker"].update(entrypoint=["/usr/bin/python3", "/opt/billionmail/local-ai/broker/server.py"]),
            lambda c: c[s]["broker"]["environment"].update(BILLIONMAIL_LOCAL_UI_PORT="4361"),
            lambda c: c[s]["broker-guard"].update(dns=["8.8.8.8"]),
            lambda c: c[s]["core-guard"].update(dns=["1.1.1.1"]),
            lambda c: c[s]["connector-guard"]["environment"].update(EDGE_IPV4="0.0.0.0/0"),
            lambda c: c[s]["connector-guard"].update(command=["broker", "run"]),
            lambda c: c[s]["core-guard"].update(healthcheck={"disable": True}),
            lambda c: c[s]["core"]["volumes"].append({"type": "volume", "source": "core-conf", "target": "/etc/ssl/mail"}),
            lambda c: c["volumes"]["core-conf"].update(driver_opts={"type": "none", "device": "/", "o": "bind"}),
            lambda c: c[s].update(postfix=copy.deepcopy(c[s]["redis"])),
            lambda c: c[s]["core"].update(depends_on={"core-guard": {"condition": "service_started"}}),
            lambda c: c[s]["cloudflared"].update(depends_on={"connector-guard": {"condition": "service_healthy"}}),
            lambda c: c[s]["pgsql"].update(network_mode="bridge"),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_DEPLOY_PROFILE=""),
            lambda c: c[s]["core"]["environment"].update(ADMIN_PASSWORD="x"),
            lambda c: c[s]["core"]["volumes"].pop(next(i for i, m in enumerate(c[s]["core"]["volumes"]) if m["target"] == "/run/secrets/okwhip-admin")),
            # MCP socket directory: exact, writable only for core, never auto-created.
            lambda c: c[s]["core"]["volumes"].pop(next(i for i, m in enumerate(c[s]["core"]["volumes"]) if m["target"] == "/run/okwhip-mcp")),
            lambda c: next(m for m in c[s]["core"]["volumes"] if m["target"] == "/run/okwhip-mcp").update(bind={"create_host_path": True}),
            lambda c: next(m for m in c[s]["core"]["volumes"] if m["target"] == "/run/okwhip-mcp").update(source="/run"),
            lambda c: next(m for m in c[s]["core"]["volumes"] if m["target"] == "/run/okwhip-mcp").update(target="/opt/billionmail/core"),
            lambda c: next(m for m in c[s]["core"]["volumes"] if m["target"] == "/etc/ssl/mail").update(read_only=False),
            lambda c: c[s]["cloudflared"]["volumes"].append(copy.deepcopy(next(m for m in c[s]["core"]["volumes"] if m["target"] == "/run/okwhip-mcp"))),
            lambda c: c[s]["broker"]["volumes"].append(copy.deepcopy(next(m for m in c[s]["core"]["volumes"] if m["target"] == "/run/okwhip-mcp"))),
            lambda c: c[s]["core"]["environment"].update(BILLIONMAIL_OKWHIP_MCP_MODE="remote-readonly"),
        ]
        for index, mutate in enumerate(cases):
            config = copy.deepcopy(self.config)
            mutate(config)
            with self.subTest(case=index), self.assertRaises(ValueError):
                self.check(config)

    def test_image_metadata_refused(self):
        for change in ({"Architecture": "arm64"}, {"Config": {"User": "root", "Labels": METADATA["Config"]["Labels"]}},
                       {"Config": {"User": "nonroot", "Labels": {**METADATA["Config"]["Labels"], "org.okwhip.core.trusted-proxy": ""}}}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.check(self.config, {**METADATA, **change})

    def test_no_host_publication_at_all(self):
        for name, service in self.config["services"].items():
            self.assertFalse(service.get("ports"), name)


@unittest.skipUnless(shutil.which("nft"), "needs nft for syntax checks")
class RuleTests(unittest.TestCase):
    ENV = {"CORE_IPV4": "172.29.252.12", "CORE_IPV6": "fd2a:7c19:37::12", "REDIS_IPV4": "172.29.252.11",
           "REDIS_IPV6": "fd2a:7c19:37::11", "BROKER_IPV4": "172.29.252.13", "BROKER_IPV6": "fd2a:7c19:37::13",
           "CONNECTOR_IPV4": "172.29.252.14", "CONNECTOR_IPV6": "fd2a:7c19:37::14",
           "BROKER_EGRESS_IPV4": "172.29.251.13", "BROKER_EGRESS_IPV6": "fd2a:7c19:38::13",
           "CONNECTOR_EGRESS_IPV4": "172.29.250.14", "CONNECTOR_EGRESS_IPV6": "fd2a:7c19:39::14",
           "RESOLVER_IPV4": "1.1.1.1", "EDGE_IPV4": "198.41.192.0/24,198.41.200.0/24", "EDGE_IPV6": "2606:4700:a0::/48"}

    def render(self, role):
        interfaces = {"internal": "eth0"} if role == "core" else {"internal": "eth0", "egress": "eth1"}
        return rules.rules(rules.configuration(self.ENV, role), interfaces)

    def test_rules_parse(self):
        for role in rules.ROLES:
            with self.subTest(role=role):
                result = subprocess.run(["nft", "-c", "-f", "-"], input=self.render(role), text=True, capture_output=True)
                self.assertEqual(result.returncode, 0, result.stderr)

    def test_no_smtp_or_arbitrary_core_egress(self):
        for role in rules.ROLES:
            text = self.render(role)
            for port in ("25", "465", "587", "2525"):
                self.assertNotIn("dport " + port + " ", text, role)
        core = self.render("core")
        self.assertNotIn("dport 443", core.split("chain output")[1])
        self.assertNotIn("dport 53", core)
        connector = self.render("connector").split("chain output")[1]
        self.assertNotIn("dport 443 ct state { new, established } ct direction original counter name https_out", connector)

    def test_wide_edge_or_resolver_refused(self):
        for key, value in (("EDGE_IPV4", "0.0.0.0/0"), ("EDGE_IPV4", "198.0.0.0/8"), ("EDGE_IPV4", "10.0.0.0/24"),
                           ("EDGE_IPV4", ""), ("RESOLVER_IPV4", "127.0.0.11"), ("EDGE_IPV6", "::/0"), ("CORE_IPV4", "8.8.8.8")):
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                rules.configuration({**self.ENV, key: value}, "connector")


class RemoteTests(unittest.TestCase):
    VALUES = {"CONSOLE_HOST": HOST, "CORE_IPV4": "172.29.252.12", "BILLIONMAIL_OKWHIP_ACCESS_AUD": "c" * 64}

    def tunnel(self):
        return {"result": {"config": {"ingress": [
            {"hostname": HOST, "service": "https://172.29.252.12:443",
             "originRequest": {"originServerName": HOST, "caPool": check_remote.CA_POOL, "http2Origin": True}},
            {"service": "http_status:404"}], "warp-routing": {"enabled": False}}}}

    def access(self, *destinations, aud="c" * 64):
        return {"result": [{"type": "self_hosted", "aud": aud, "destinations": [{"type": "public", "uri": d} for d in destinations]},
                           {"type": "self_hosted", "aud": "d" * 64, "destinations": [{"type": "public", "uri": "other.example.net"}]}]}

    def test_expected_objects_accepted(self):
        check_remote.check_tunnel(self.tunnel(), self.VALUES)
        check_remote.check_access(self.access(HOST + "/api/okwhip/auth/cf/login", HOST + "/api/okwhip/auth/cf/bind"), self.VALUES)

    def test_tunnel_bypasses_refused(self):
        def rule(c):
            return c["result"]["config"]["ingress"][0]
        cases = [lambda c: rule(c).update(service="http://172.29.252.12:80"),
                 lambda c: rule(c)["originRequest"].update(noTLSVerify=True),
                 lambda c: rule(c)["originRequest"].pop("caPool"),
                 lambda c: rule(c)["originRequest"].update(originServerName="other.example.com"),
                 lambda c: rule(c)["originRequest"].update(access={"required": True, "teamName": "t", "audTag": ["x"]}),
                 lambda c: rule(c)["originRequest"].update(proxyType="socks"),
                 lambda c: rule(c).update(path="/admin"),
                 lambda c: rule(c).update(hostname="*.example.com"),
                 lambda c: c["result"]["config"]["ingress"].insert(1, {"hostname": "ssh.example.com", "service": "ssh://172.29.252.12:22"}),
                 lambda c: c["result"]["config"]["ingress"][1].update(service="https://172.29.252.12:443"),
                 lambda c: c["result"]["config"]["warp-routing"].update(enabled=True)]
        for index, mutate in enumerate(cases):
            document = self.tunnel()
            mutate(document)
            with self.subTest(case=index), self.assertRaises(ValueError):
                check_remote.check_tunnel(document, self.VALUES)

    def test_access_beyond_sign_in_paths_refused(self):
        login, bind = HOST + "/api/okwhip/auth/cf/login", HOST + "/api/okwhip/auth/cf/bind"
        cases = [self.access(HOST), self.access(login, bind, HOST + "/"), self.access("*.example.com"),
                 self.access(login, bind, HOST + "/api/*"), self.access(login), self.access(login, bind, aud="e" * 64),
                 {"result": self.access(login, bind)["result"] + [{"type": "self_hosted", "aud": "f" * 64, "domain": HOST}]}]
        for index, document in enumerate(cases):
            with self.subTest(case=index), self.assertRaises(ValueError):
                check_remote.check_access(document, self.VALUES)
        with self.assertRaises(ValueError):
            check_remote.check_access(self.access(login, bind), {**self.VALUES, "BILLIONMAIL_OKWHIP_ACCESS_AUD": ""})
        check_remote.check_access({"result": []}, {**self.VALUES, "BILLIONMAIL_OKWHIP_ACCESS_AUD": ""})


class EntryTests(unittest.TestCase):
    def test_broker_entry_never_starts_ui_proxy(self):
        source = (REPO / "deploy/production/broker_entry.py").read_text()
        self.assertNotIn("make_server", source)
        self.assertNotIn("ui_proxy", source.replace("local UI reverse proxy", ""))
        self.assertIn('guard("broker")', source)

    def test_core_entry_attests_before_exec(self):
        source = (REPO / "deploy/production/core_entry.py").read_text()
        self.assertLess(source.index('guard("core")'), source.index("os.execv"))
        self.assertLess(source.index('mode != "remote-readonly"'), source.index("os.execv"))
        self.assertLess(source.index("never opens a TCP port"), source.index("os.execv"))

    def test_host_files_for_mcp(self):
        tmpfiles = (REPO / "deploy/production/mcp/okwhip-mcp.tmpfiles.conf").read_text().split("\n")
        self.assertIn("d /run/okwhip-mcp 2750 root okwhip-mcp - -", tmpfiles)
        sshd = (REPO / "deploy/production/mcp/okwhip-mcp.sshd.conf").read_text()
        for line in ("Match User okwhip-mcp", "AuthenticationMethods publickey", "PermitTTY no", "AllowTcpForwarding no",
                     "X11Forwarding no", "AllowAgentForwarding no", "PermitTunnel no", "PermitUserRC no", "AllowStreamLocalForwarding no"):
            self.assertIn(line, sshd)
        self.assertFalse(any(line.strip().startswith("ForceCommand") for line in sshd.splitlines()))  # fixed per key line
        keys = (REPO / "deploy/production/mcp/authorized_keys.example").read_text()
        for client in ("claude-remote", "codex-remote"):
            self.assertIn('restrict,command="/usr/local/libexec/okwhip-mcp-relay ' + client + '" ', keys)


if __name__ == "__main__":
    unittest.main(verbosity=2)
