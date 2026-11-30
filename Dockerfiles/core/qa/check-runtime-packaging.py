#!/usr/bin/env python3
"""Run inside the built image with network=none, read-only rootfs and /tmp tmpfs."""
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"
import fail2ban.client.fail2banclient
import fail2ban.server.server


def run(*args):
    result = subprocess.run(args, capture_output=True, text=True, timeout=20)
    if result.returncode:
        raise RuntimeError("command failed: " + args[0] + " (exit " + str(result.returncode) + ")")
    return result.stdout.strip(), result.stderr.strip()


package_root = Path(fail2ban.__path__[0]).resolve()
assert package_root.name == "fail2ban" and package_root.parent.name == "site-packages"
assert not (package_root / "tests").exists()
assert not list(Path("/usr/lib").glob("python*/site-packages/fail2ban/tests"))
modules = {
    name: ([module.__file__] if getattr(module, "__file__", None) else list(getattr(module, "__path__", [])))
    for name, module in sys.modules.items()
    if name == "fail2ban" or name.startswith("fail2ban.")
}
assert len(modules) >= 35 and not any(name.startswith("fail2ban.tests") for name in modules)
assert all(paths and all(Path(value).resolve().is_relative_to(package_root) for value in paths) for paths in modules.values())
marker = re.compile(rb"-----BEGIN (?:OPENSSH |RSA |EC |DSA )?PRIVATE KEY-----")
scanned_files = 0
for entry in package_root.rglob("*"):
    if entry.is_file():
        scanned_files += 1
        assert not marker.search(entry.read_bytes()), "unexpected private-key marker in fail2ban runtime"

packages = run("apk", "--no-network", "info", "-v")[0].splitlines()
expected = [
    "bash-5.3.9-r1", "ca-certificates-20261020-r0", "curl-8.23.0-r0",
    "supervisor-4.3.0-r1", "rsyslog-8.2610.0-r1", "tzdata-2026f-r0",
    "busybox-extras-1.37.0-r31", "postgresql18-client-18.7-r0",
    "fail2ban-1.1.0-r3", "iptables-1.8.13-r0", "ipset-7.24-r0",
]
assert set(expected).issubset(packages)
assert "fail2ban-pyc-1.1.0-r3" in packages

with tempfile.TemporaryDirectory(prefix="fail2ban-packaging-", dir="/tmp") as temporary:
    config = Path(temporary)
    (config / "filter.d").mkdir()
    (config / "action.d").mkdir()
    (config / "fixture.log").write_text("FAILED 192.0.2.10\n")
    (config / "fail2ban.conf").write_text(
        "[Definition]\nloglevel = ERROR\nlogtarget = STDERR\n"
        "socket = " + temporary + "/server.sock\npidfile = " + temporary + "/server.pid\n"
        "dbfile = None\n"
    )
    (config / "jail.conf").write_text(
        "[DEFAULT]\nbackend = polling\nusedns = no\nfindtime = 60\nbantime = 60\nmaxretry = 3\n"
        "[packaging]\nenabled = true\nfilter = packaging\naction = packaging\nlogpath = "
        + temporary + "/fixture.log\n"
    )
    (config / "filter.d/packaging.conf").write_text("[Definition]\nfailregex = ^FAILED <HOST>$\n")
    (config / "action.d/packaging.conf").write_text(
        "[Definition]\nactionstart =\nactionstop =\nactioncheck =\n"
        "actionban = /bin/true\nactionunban = /bin/true\n"
    )
    config_stdout, config_stderr = run("fail2ban-client", "-t", "-c", temporary)
    assert not (config / "server.sock").exists() and not (config / "server.pid").exists()

result = {
    "uname_m": platform.machine(),
    "apk_arch": run("apk", "--print-arch")[0],
    "alpine_release": Path("/etc/alpine-release").read_text().strip(),
    "fail2ban_version": run("fail2ban-client", "--version")[0],
    "supervisor_version": run("supervisord", "--version")[0],
    "psql_version": run("psql", "--version")[0],
    "retained_fail2ban_runtime_modules": sorted(modules),
    "fail2ban_runtime_files_scanned": scanned_files,
    "fail2ban_tests_absent": True,
    "fail2ban_runtime_private_key_markers": 0,
    "pinned_requested_packages": expected,
    "installed_packages": packages,
    "fail2ban_synthetic_configuration_test": {"exit_code": 0, "stdout": config_stdout, "stderr": config_stderr},
    "binary_sha256": hashlib.sha256(Path("/opt/billionmail/core/billionmail").read_bytes()).hexdigest(),
    "limits": "No daemon/firewall execution, mail entrypoint or full application startup; package versions alone do not pin future transitive repository contents.",
}
assert result["uname_m"] == "x86_64" and result["apk_arch"] == "x86_64"
assert result["alpine_release"] == "3.24.4"
assert result["fail2ban_version"] == "Fail2Ban v1.1.0"
print(json.dumps(result, indent=2))
