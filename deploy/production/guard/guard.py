#!/usr/bin/env python3
"""Install and continuously check one role's rules in this guard's own netns.

Usage: guard.py <core|broker|connector> <run|install|health|counters>
Okwhip modification, 2026-11-30.
"""
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import secrets
import socket
import struct
import subprocess
import sys
import time

from rules import POLICY, ROLES, TABLE, canonical, configuration, rules

STATE = Path("/run/production-guard")


def command(args, text=None, check=True):
    result = subprocess.run(args, input=text, text=True, capture_output=True, timeout=5)
    if check and result.returncode:
        raise RuntimeError("guard command failed: " + args[0])
    return result


def netns():
    return os.stat("/proc/self/ns/net").st_ino


def ipv4_of(name):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as descriptor:
        response = fcntl.ioctl(descriptor, 0x8915, struct.pack("256s", name.encode()[:15]))
    return socket.inet_ntoa(response[20:24])


def ipv6_of(name):
    return [str(ipaddress.IPv6Address(int(line.split()[0], 16)))
            for line in Path("/proc/net/if_inet6").read_text().splitlines() if line.split()[-1] == name]


def discover(config):
    """Map the role's expected addresses to interface names; refuse anything else."""
    role = config["ROLE"]
    wanted = {"internal": (config[role.upper() + "_IPV4"], config[role.upper() + "_IPV6"])}
    if role != "core":
        wanted["egress"] = (config["EGRESS_IPV4"], config["EGRESS_IPV6"])
    names = {name for _, name in socket.if_nameindex()} - {"lo"}
    if len(names) != len(wanted):
        raise RuntimeError("unexpected interfaces; refusing policy installation")
    found = {}
    for name in names:
        try:
            address4 = ipv4_of(name)
        except OSError:
            raise RuntimeError("interface without IPv4; refusing policy installation")
        matches = [key for key, (v4, _) in wanted.items() if v4 == address4]
        if len(matches) != 1:
            raise RuntimeError("unexpected IPv4; refusing policy installation")
        key = matches[0]
        addresses = ipv6_of(name)
        v6 = wanted[key][1]
        if v6 not in addresses or any(not ipaddress.ip_address(x).is_link_local and x != v6 for x in addresses):
            raise RuntimeError("unexpected IPv6; refusing policy installation")
        found[key] = name
    if set(found) != set(wanted):
        raise RuntimeError("missing interface; refusing policy installation")
    return found


def atomic_json(path, value):
    temporary = path.with_name(path.name + ".tmp")
    descriptor = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
    with os.fdopen(descriptor, "w") as stream:
        json.dump(value, stream, sort_keys=True)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def current():
    return json.loads(command(["nft", "-j", "list", "table", "inet", TABLE]).stdout)


def install(role):
    config = configuration(os.environ, role)
    interfaces = discover(config)
    STATE.mkdir(mode=0o700, exist_ok=True)
    STATE.chmod(0o700)
    (STATE / "ready.json").unlink(missing_ok=True)
    exists = command(["nft", "list", "table", "inet", TABLE], check=False).returncode == 0
    policy = rules(config, interfaces, replace=exists)
    command(["nft", "-c", "-f", "-"], policy)
    command(["nft", "-f", "-"], policy)
    expected = current()
    atomic_json(STATE / "expected.json", expected)
    atomic_json(STATE / "ready.json", {
        "netns_inode": netns(), "rules_sha256": hashlib.sha256(canonical(expected)).hexdigest(),
        "generation": secrets.token_hex(16), "policy": POLICY, "role": role, "delivery_enabled": False,
        "interfaces": interfaces, "broker_ipv4": config["BROKER_IPV4"], "broker_port": 8088,
    })


def health(role):
    ready = json.loads((STATE / "ready.json").read_text())
    expected = json.loads((STATE / "expected.json").read_text())
    config = configuration(os.environ, role)
    if ready.get("role") != role or ready.get("policy") != POLICY or ready.get("delivery_enabled") is not False:
        raise RuntimeError("invalid guard readiness")
    if ready.get("netns_inode") != netns() or ready.get("broker_ipv4") != config["BROKER_IPV4"]:
        raise RuntimeError("guard namespace or target changed")
    if discover(config) != ready.get("interfaces"):
        raise RuntimeError("guard interfaces changed")
    if hashlib.sha256(canonical(expected)).hexdigest() != ready["rules_sha256"] or canonical(current()) != canonical(expected):
        raise RuntimeError("guard rules changed")


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in ROLES:
        raise RuntimeError("usage: guard.py <core|broker|connector> <run|install|health|counters>")
    role, action = sys.argv[1], sys.argv[2]
    if action == "install":
        install(role)
    elif action == "health":
        health(role)
    elif action == "counters":
        print(json.dumps({entry["counter"]["name"]: entry["counter"].get("packets", 0)
                          for entry in current()["nftables"] if "counter" in entry}, sort_keys=True))
    elif action == "run":
        install(role)
        while True:
            time.sleep(1)
            health(role)
    else:
        raise RuntimeError("unsupported guard action")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        (STATE / "ready.json").unlink(missing_ok=True)
        print("production guard refused: " + str(error), file=sys.stderr)
        sys.exit(1)
