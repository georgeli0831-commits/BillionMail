#!/usr/bin/env python3
"""Read-only fresh binding of the production bridges and WAN on this host.

Never writes, never guesses: each production network must exist with the
owner/profile labels and the exact static IPAM of the validated state, and its
Linux bridge must be Docker's default br-<id12> name. The WAN is the single
default-route device per family. It also reads, per egress bridge, the host's
own link-local address (for exact ND rules) and checks that the IPv6 gateway
is on the bridge, and records both br_netfilter paths and the MTUs. Prints the
binding JSON for host_rules.py.

Usage: bind.py /absolute/state
Okwhip modification, 2026-11-30.
"""
import json
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import state as profile  # noqa: E402

NETWORKS = {"isolated": "INTERNAL", "broker-egress": "BROKER_EGRESS", "tunnel-egress": "TUNNEL_EGRESS"}
ENV = {"PATH": "/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL": "C"}


def read(args):
    result = subprocess.run(args, capture_output=True, text=True, timeout=10, env=ENV)
    if result.returncode or result.stderr:
        raise RuntimeError("read-only command failed: " + args[0])
    return result.stdout


def bridges(values, inspect):
    found = {}
    for role, prefix in NETWORKS.items():
        data = inspect(profile.PROJECT + "_" + role)
        labels = data.get("Labels") or {}
        if (labels.get(profile.OWNER_LABEL) != values["OWNER_ID"] or labels.get(profile.PROFILE_LABEL) != profile.PROFILE
                or labels.get("com.docker.compose.network") != role or data.get("Driver") != "bridge"
                or data.get("Options") or bool(data.get("Internal")) != (role == "isolated") or not data.get("EnableIPv6")):
            raise ValueError("production network identity/options mismatch: " + role)
        ipam = [{k.lower(): v for k, v in item.items() if k in ("Subnet", "Gateway")}
                for item in (data.get("IPAM") or {}).get("Config") or []]
        wanted = [{"subnet": values[prefix + "_NET" + v], "gateway": values[prefix + "_GATEWAY" + v]} for v in "46"]
        if sorted(ipam, key=json.dumps) != sorted(wanted, key=json.dumps):
            raise ValueError("production network address plan mismatch: " + role)
        found[role] = "br-" + data["Id"][:12]
    return found


def wan(routes):
    devices = {r.get("dev") for r in routes if r.get("dst") == "default"}
    if len(devices) > 1:
        raise ValueError("ambiguous default route")
    return devices.pop() if devices else None


def bridge_addresses(addrs, gateway6):
    """From `ip -j -6 addr show dev <bridge>`: the gateway must be present; the
    host link-local is returned when exactly one exists (None when absent)."""
    found = [a.get("local") for item in addrs for a in item.get("addr_info") or []]
    if gateway6 not in found:
        raise ValueError("IPv6 gateway missing from bridge")
    lls = [a for a in found if a and a.lower().startswith("fe80:")]
    if len(lls) > 1:
        raise ValueError("ambiguous host link-local address")
    return lls[0] if lls else None


def sysctl(name):
    path = Path("/proc/sys/net/bridge", name)
    return path.read_text().strip() if path.exists() else "absent"


def main():
    values, _ = profile.load(Path(sys.argv[1]), check_owner_files=False)

    def inspect(name):
        return json.loads(read(["docker", "network", "inspect", name]))[0]

    binding = bridges(values, inspect)
    for name in binding.values():
        if not Path("/sys/class/net", name, "bridge").is_dir():
            raise ValueError("bridge interface missing: " + name)
    binding["wan4"] = wan(json.loads(read(["ip", "-j", "-4", "route", "show", "default"])))
    binding["wan6"] = wan(json.loads(read(["ip", "-j", "-6", "route", "show", "default"])))
    if not binding["wan4"]:
        raise ValueError("one IPv4 default route required")
    binding["link_local"] = {}
    for role in ("broker-egress", "tunnel-egress"):
        addrs = json.loads(read(["ip", "-j", "-6", "addr", "show", "dev", binding[role]]))
        binding["link_local"][role] = bridge_addresses(addrs, values[NETWORKS[role] + "_GATEWAY6"])
    # Same-bridge traffic reaches the host forward hook only when these are 1.
    binding["bridge_nf_call_iptables"] = sysctl("bridge-nf-call-iptables")
    binding["bridge_nf_call_ip6tables"] = sysctl("bridge-nf-call-ip6tables")
    binding["mtu"] = {name: int(Path("/sys/class/net", name, "mtu").read_text())
                      for name in {binding[r] for r in NETWORKS} | {binding["wan4"], binding["wan6"]} - {None}}
    print(json.dumps(binding, sort_keys=True))


if __name__ == "__main__":
    try:
        if len(sys.argv) != 2:
            raise ValueError("usage: bind.py /absolute/state")
        main()
    except Exception as error:
        print("Host binding refused: " + str(error), file=sys.stderr)
        sys.exit(1)
