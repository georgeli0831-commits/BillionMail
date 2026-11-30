#!/usr/bin/env python3
"""Install and continuously check rules only in this guard's private Docker netns."""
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

from rules import TABLE, canonical, configuration, rules

STATE = Path("/run/local-ai-guard")


def command(args, text=None, check=True):
    result = subprocess.run(args, input=text, text=True, capture_output=True, timeout=5)
    if check and result.returncode:
        raise RuntimeError("guard command failed: " + args[0])
    return result


def netns():
    return os.stat("/proc/self/ns/net").st_ino


def check_namespace(config):
    if {name for _, name in socket.if_nameindex()} != {"lo", "eth0"}:
        raise RuntimeError("unexpected interfaces; refusing policy installation")
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as descriptor:
        response = fcntl.ioctl(descriptor, 0x8915, struct.pack("256s", b"eth0"))
    if socket.inet_ntoa(response[20:24]) != config["CONSOLE_IPV4"]:
        raise RuntimeError("unexpected IPv4; refusing policy installation")
    addresses = [str(ipaddress.IPv6Address(int(line.split()[0], 16)))
                 for line in Path("/proc/net/if_inet6").read_text().splitlines() if line.split()[-1] == "eth0"]
    if config["CONSOLE_IPV6"] not in addresses or any(not ipaddress.ip_address(x).is_link_local and x != config["CONSOLE_IPV6"] for x in addresses):
        raise RuntimeError("unexpected IPv6; refusing policy installation")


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


def install():
    config = configuration(os.environ)
    check_namespace(config)
    STATE.mkdir(mode=0o700, exist_ok=True)
    STATE.chmod(0o700)
    (STATE / "ready.json").unlink(missing_ok=True)
    exists = command(["nft", "list", "table", "inet", TABLE], check=False).returncode == 0
    policy = rules(config, replace=exists)
    command(["nft", "-c", "-f", "-"], policy)
    command(["nft", "-f", "-"], policy)
    expected = current()
    atomic_json(STATE / "expected.json", expected)
    atomic_json(STATE / "ready.json", {"netns_inode": netns(), "rules_sha256": hashlib.sha256(canonical(expected)).hexdigest(),
                                      "generation": secrets.token_hex(16), "policy": "local-ai-v1", "delivery_enabled": False, "broker_ipv4": config["BROKER_IPV4"], "broker_ipv6": config["BROKER_IPV6"], "broker_port": 8088})


def health():
    ready = json.loads((STATE / "ready.json").read_text())
    expected = json.loads((STATE / "expected.json").read_text())
    config = configuration(os.environ)
    if ready.get("broker_ipv4") != config["BROKER_IPV4"] or ready.get("broker_ipv6") != config["BROKER_IPV6"] or ready.get("broker_port") != 8088:
        raise RuntimeError("guard broker target changed")
    if ready["netns_inode"] != netns() or ready["delivery_enabled"] is not False or ready["policy"] != "local-ai-v1":
        raise RuntimeError("invalid guard readiness")
    if hashlib.sha256(canonical(expected)).hexdigest() != ready["rules_sha256"] or canonical(current()) != canonical(expected):
        raise RuntimeError("guard rules changed")


def main():
    action = sys.argv[1] if len(sys.argv) == 2 else ""
    if action == "install":
        install()
    elif action == "health":
        health()
    elif action == "counters":
        print(json.dumps({entry["counter"]["name"]: entry["counter"].get("packets", 0)
                          for entry in current()["nftables"] if "counter" in entry}, sort_keys=True))
    elif action == "run":
        install()
        while True:
            time.sleep(1)
            health()
    else:
        raise RuntimeError("unsupported guard action")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        (STATE / "ready.json").unlink(missing_ok=True)
        print("console guard refused: " + str(error), file=sys.stderr)
        sys.exit(1)
