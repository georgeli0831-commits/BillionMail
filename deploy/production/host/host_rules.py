"""Host forward policy for the production profile (pure; never applied here).

Replaces the lean HOST_ONLY "forward: drop everything" chain for exactly the
production bridges. Input/output host rules (SSH key entry only, no root egress,
containers -> host dropped) stay as reviewed in the lean host profile; this
module only describes forwarded packets. Docker's own tables are not touched;
a packet must be accepted by Docker's chains and by this chain.

Every accept names the bridge, the exact endpoint addresses and ports, and the
conntrack direction. Replies are matched by their own tuple, never by a bare
"established" rule. Everything else, including SMTP, is counted and dropped.
Okwhip modification, 2026-11-30.
"""
import ipaddress
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "guard"))
from rules import NON_PUBLIC4, NON_PUBLIC6, _public_networks  # noqa: E402

TABLE = "okwhip_production_host"
POLICY = "production-host-v1"
IFNAME = re.compile(r"[A-Za-z0-9_.-]{1,15}")
BRIDGE = re.compile(r"br-[0-9a-f]{12}")
COUNTERS = ("redis", "broker_api", "origin", "broker_https", "broker_dns", "edge", "connector_dns",
            "drop_smtp", "drop_other")
SMTP_PORTS = "{ 25, 465, 587, 2525 }"


def _ifname(value, bridge=False):
    if not isinstance(value, str) or not (BRIDGE if bridge else IFNAME).fullmatch(value) or value == "lo":
        raise ValueError("exact interface name required")
    return value


def configuration(values, binding):
    """values: validated production runtime values; binding: fresh host read (bind.py)."""
    config = {k: str(ipaddress.ip_address(values[k])) for k in (
        "CORE_IPV4", "CORE_IPV6", "REDIS_IPV4", "REDIS_IPV6", "BROKER_IPV4", "BROKER_IPV6",
        "CONNECTOR_IPV4", "CONNECTOR_IPV6", "BROKER_EGRESS_IPV4", "BROKER_EGRESS_IPV6",
        "CONNECTOR_EGRESS_IPV4", "CONNECTOR_EGRESS_IPV6", "RESOLVER_IPV4")}
    config["EDGE_IPV4"] = _public_networks(values["EDGE_IPV4"], 4)
    config["EDGE_IPV6"] = _public_networks(values.get("EDGE_IPV6", ""), 6)
    if not config["EDGE_IPV4"]:
        raise ValueError("reviewed edge IPv4 targets required")
    bridges = {k: _ifname(binding[k], bridge=True) for k in ("isolated", "broker-egress", "tunnel-egress")}
    if len(set(bridges.values())) != 3:
        raise ValueError("three distinct production bridges required")
    config["BRIDGES"] = bridges
    config["WAN4"] = _ifname(binding["wan4"])
    config["WAN6"] = _ifname(binding["wan6"]) if binding.get("wan6") else None
    if config["WAN4"] in bridges.values() or config["WAN6"] in bridges.values():
        raise ValueError("WAN cannot be a production bridge")
    return config


def _pair(iif, oif, family, src, dst, l4, port, counter, outbound=True):
    """Original direction from src to dst:port, and its exact reply."""
    ip = "ip" if family == 4 else "ip6"
    forward = (f'  iifname "{iif}" oifname "{oif}" {ip} saddr {src} {ip} daddr {dst} {l4} dport {port} '
               f'ct state {{ new, established }} ct direction original counter name {counter} accept')
    back = (f'  iifname "{oif}" oifname "{iif}" {ip} saddr {dst} {ip} daddr {src} {l4} sport {port} '
            f'ct state established ct direction reply counter name {counter} accept')
    return [forward, back]


def _set(items):
    return "{ " + ", ".join(items) + " }"


def rules(config, replace=False):
    b = config["BRIDGES"]
    inner, broker, tunnel = b["isolated"], b["broker-egress"], b["tunnel-egress"]
    lines = (["delete table inet " + TABLE] if replace else []) + ["table inet " + TABLE + " {"]
    lines += [" counter " + name + " {}" for name in COUNTERS]
    lines += [" chain forward {", "  type filter hook forward priority filter - 5; policy drop;",
              "  ct state invalid counter name drop_other drop",
              f"  tcp dport {SMTP_PORTS} counter name drop_smtp drop"]
    for v in ("4", "6"):
        c, r, k, n = (config[x + "_IPV" + v] for x in ("CORE", "REDIS", "BROKER", "CONNECTOR"))
        lines += _pair(inner, inner, int(v), c, r, "tcp", 6379, "redis")
        lines += _pair(inner, inner, int(v), c, k, "tcp", 8088, "broker_api")
        lines += _pair(inner, inner, int(v), n, c, "tcp", 443, "origin")
    wans = [(4, config["WAN4"])] + ([(6, config["WAN6"])] if config["WAN6"] else [])
    resolver = config["RESOLVER_IPV4"]
    for family, wan in wans:
        ip = "ip" if family == 4 else "ip6"
        egress = config["BROKER_EGRESS_IPV" + str(family)]
        nonpublic = _set(NON_PUBLIC4 if family == 4 else NON_PUBLIC6)
        lines += [
            f'  iifname "{broker}" oifname "{wan}" {ip} saddr {egress} {ip} daddr != {nonpublic} tcp dport 443 '
            f'ct state {{ new, established }} ct direction original counter name broker_https accept',
            f'  iifname "{wan}" oifname "{broker}" {ip} saddr != {nonpublic} {ip} daddr {egress} tcp sport 443 '
            f'ct state established ct direction reply counter name broker_https accept',
        ]
        edges = config["EDGE_IPV" + str(family)]
        connector = config["CONNECTOR_EGRESS_IPV" + str(family)]
        if edges:
            lines += _pair(tunnel, wan, family, connector, _set(edges), "tcp", 7844, "edge")
        if family == 4:
            for l4 in ("udp", "tcp"):
                lines += _pair(broker, wan, 4, egress, resolver, l4, 53, "broker_dns")
                lines += _pair(tunnel, wan, 4, connector, resolver, l4, 53, "connector_dns")
    lines += ["  counter name drop_other drop", " }", "}"]
    return "\n".join(lines) + "\n"
