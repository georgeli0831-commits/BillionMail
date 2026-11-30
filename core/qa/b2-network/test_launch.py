#!/usr/bin/env python3
"""Structure/config tests; image metadata is stubbed, no containers are started."""
import copy
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

REPO = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("console_launch", REPO / "deploy/console/launch.py")
launch = importlib.util.module_from_spec(spec)
spec.loader.exec_module(launch)


class LauncherTests(unittest.TestCase):
    def setUp(self):
        clean_docker = patch.dict(os.environ, {"DOCKER_HOST": "", "DOCKER_CONTEXT": ""})
        clean_docker.start()
        self.addCleanup(clean_docker.stop)
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.path = Path(self.temporary.name) / "runtime.env"
        self.values = dict(line.split("=", 1) for line in (REPO / "deploy/console/runtime.env.example").read_text().splitlines() if line and not line.startswith("#"))
        for key in ("CORE_IMAGE", "GUARD_IMAGE", "PG_IMAGE", "REDIS_IMAGE"):
            self.values[key] = "synthetic/fixture@sha256:" + "a" * 64
        self.values.update(DBPASS="synthetic_db_secret_for_fixture_001", REDISPASS="synthetic_redis_secret_for_fixture_002",
                           ADMIN_PASSWORD="synthetic_admin_secret_for_fixture_003", SafePath="fixture_private_route")
        self.write()

    def write(self):
        self.path.write_text("".join(key + "=" + value + "\n" for key, value in self.values.items()))
        self.path.chmod(0o600)

    def baseline(self):
        env = {"PATH": os.environ["PATH"], "HOME": str(Path.home()), **self.values, "RUNTIME_ENV": str(self.path)}
        command = ["docker", "compose", "-p", launch.PROJECT, "-f", str(REPO / "deploy/console/compose.yaml"), "--env-file", str(self.path), "config", "--format", "json"]
        result = subprocess.run(command, capture_output=True, text=True, env=env, timeout=30)
        self.assertEqual(result.returncode, 0, "fixed compose must render")
        return json.loads(result.stdout)

    def check_rendered(self, config):
        def fake(command, env=None):
            if command[:3] == ["docker", "context", "inspect"]:
                return json.dumps([{"Endpoints": {"docker": {"Host": "unix:///fixture/docker.sock"}}}])
            if command[:3] == ["docker", "image", "inspect"]:
                return json.dumps([{"Os": "linux", "Architecture": "amd64", "Config": {"Labels": {"org.okwhip.console-guard.policy": "console-v1"}}}])
            if command[:2] == ["docker", "compose"]:
                return json.dumps(config)
            raise AssertionError("unexpected command")
        with patch.object(launch, "execute", side_effect=fake):
            return launch.rendered(self.values, self.path)

    def test_valid_private_env_and_actual_compose_structure(self):
        _, networks = launch.private_env(self.path)
        self.assertEqual([network.prefixlen for network in networks], [24, 64])
        self.check_rendered(self.baseline())

    def test_secret_placeholder_and_world_readable_file_refused(self):
        self.values["DBPASS"] = "REPLACE_WITH_PRIVATE_DATABASE_SECRET"
        self.write()
        with self.assertRaises(ValueError):
            launch.private_env(self.path)
        self.path.chmod(0o644)
        with self.assertRaises(ValueError):
            launch.private_env(self.path)

    def test_mutable_image_interpolation_and_bad_network_refused(self):
        for key, value in (("CORE_IMAGE", "billionmail/core:4.9.0"), ("DBPASS", "$(unsafe)"),
                           ("CONSOLE_NET4", "0.0.0.0/0"), ("CONSOLE_IPV4", "127.0.0.1"),
                           ("BILLIONMAIL_MAIL_DELIVERY_ENABLED", "true"),
                           ("IP_WHITELIST_ENABLE", "TRUE"), ("IP_WHITELIST_ENABLE", "true")):
            old = self.values[key]
            self.values[key] = value
            self.write()
            with self.subTest(key=key), self.assertRaises(ValueError):
                launch.private_env(self.path)
            self.values[key] = old

    def test_rendered_bypasses_refused(self):
        baseline = self.baseline()
        mutations = [
            lambda c: c["services"]["core"].update(ports=[{"target": 80, "published": "80"}]),
            lambda c: c["services"]["core"].update(network_mode="host"),
            lambda c: c["services"]["core"].update(cap_add=["NET_ADMIN"]),
            lambda c: c["services"]["guard"].update(privileged=True),
            lambda c: c["services"].update(postfix=copy.deepcopy(c["services"]["redis"])),
            lambda c: c["networks"]["isolated"].update(internal=False),
            lambda c: c["services"]["core"]["environment"].update(BILLIONMAIL_MAIL_DELIVERY_ENABLED="true"),
            lambda c: c["services"]["core"]["volumes"].append({"type": "bind", "source": "/var/run/docker.sock", "target": "/var/run/docker.sock", "read_only": True}),
            lambda c: c["services"]["core"].update(command=["/bin/sh"]),
            lambda c: c["services"]["guard"].update(networks={"isolated": {}, "outside": {}}),
            lambda c: c["volumes"]["guard-state"].update(driver_opts={"type": "none", "device": "/", "o": "bind"}),
            lambda c: c["services"]["core"].update(extra_hosts=["redis=172.29.254.11"]),
            lambda c: c["services"]["guard"].update(extra_hosts=["redis=203.0.113.1"]),
            lambda c: c["services"]["guard"].update(platform="linux/arm64"),
            lambda c: c["services"]["core"].update(healthcheck={"disable": True}),
        ]
        for number, mutate in enumerate(mutations):
            config = copy.deepcopy(baseline)
            mutate(config)
            with self.subTest(case=number), self.assertRaises(ValueError):
                self.check_rendered(config)

    def test_foreign_subnet_overlap_refused(self):
        def fake(command, env=None):
            return "foreign\n" if command[1:3] == ["network", "ls"] else json.dumps([{"IPAM": {"Config": [{"Subnet": "172.29.254.0/24"}]}, "Labels": {}}])
        with patch.object(launch, "execute", side_effect=fake), self.assertRaises(ValueError):
            launch.check_conflicts([launch.ipaddress.ip_network("172.29.254.0/24")], {})

    def test_dual_host_context_refused_before_any_docker_command(self):
        with patch.dict(os.environ, {"DOCKER_HOST": "unix:///fixture/docker.sock", "DOCKER_CONTEXT": "remote"}), patch.object(launch, "execute") as commands:
            with self.assertRaises(ValueError):
                launch.local_engine(self.values, self.path)
            commands.assert_not_called()

    def test_remote_context_only_reads_local_metadata_then_refuses(self):
        metadata = json.dumps([{"Endpoints": {"docker": {"Host": "ssh://remote.invalid"}}}])
        with patch.dict(os.environ, {"DOCKER_CONTEXT": "remote"}), patch.object(launch, "execute", return_value=metadata) as commands:
            with self.assertRaises(ValueError):
                launch.local_engine(self.values, self.path)
            self.assertEqual(commands.call_count, 1)
            self.assertEqual(commands.call_args.args[0], ["docker", "context", "inspect", "remote"])

    def test_single_local_host_is_frozen_for_every_network_command(self):
        with patch.dict(os.environ, {"DOCKER_HOST": "unix:///fixture/one.sock"}), patch.object(launch, "execute") as commands:
            env = launch.local_engine(self.values, self.path)
            commands.assert_not_called()
            self.assertNotIn("DOCKER_CONTEXT", env)
            self.assertEqual(env["DOCKER_HOST"], "unix:///fixture/one.sock")
            commands.return_value = ""
            launch.check_conflicts([], env)
            self.assertIs(commands.call_args.args[1], env)

    def test_overlays_or_extra_arguments_refused_before_access(self):
        with patch.object(launch.sys, "argv", ["launch.py", "up", "/fixture/runtime.env", "-f", "/outside.yaml"]), self.assertRaises(ValueError):
            launch.main()


if __name__ == "__main__":
    unittest.main(verbosity=2)
