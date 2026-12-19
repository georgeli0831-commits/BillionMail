"""Host forward policy for the production profile (pure; never applied here).

Replaces the lean HOST_ONLY "forward: drop everything" chain for exactly the
production bridges, and adds the IPv6 neighbour-discovery control plane the
egress bridges need to the lean input/output chains, in one nft transaction
(`transaction`). Business traffic from containers to the host stays dropped by
lean: the inserted input/output rules are ICMPv6 NS/NA with hop limit 255,
code 0, an exact bridge, exact gateway/endpoint addresses and an exact target,
plus PMTU errors the host itself sends for an allowed flow. Docker's own tables
are not touched; a packet must be accepted by Docker's chains and by ours.

Every forward accept names the bridge, the exact endpoint addresses and ports,
and the conntrack direction. Replies are matched by their own tuple, never by a
bare "established" rule, and ICMP errors only by the exact original tuple of an
allowed flow (`ct original ...`), never by a bare "related" rule. AliMail
opt-in permits only pinned broker IPv4/port pairs. All other SMTP is dropped.
Okwhip modification, 2026-11-30.
"""
import ipaddress
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "guard"))
from rules import NON_PUBLIC4, NON_PUBLIC6, _public_networks, alimail_targets  # noqa: E402

TABLE = "okwhip_production_host"
POLICY = "production-host-v1"
IFNAME = re.compile(r"[A-Za-z0-9_.-]{1,15}")
BRIDGE = re.compile(r"br-[0-9a-f]{12}")
COUNTERS = ("redis", "broker_api", "origin", "broker_https", "broker_dns", "edge", "connector_dns",
            "nd", "icmp_error", "drop_smtp", "drop_other")
CHAIN = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
LINK_LOCAL = ipaddress.ip_network("fe80::/64")
# Errors needed for path MTU discovery and prompt failure. time-exceeded and
# parameter-problem are not needed by these TCP/DNS flows and are not allowed.
ERRORS = {4: "icmp type destination-unreachable", 6: "icmpv6 type { destination-unreachable, packet-too-big }"}
# What the host itself may send back to a container for an allowed flow (PMTU only).
HOST_ERRORS = {4: "icmp type destination-unreachable icmp code frag-needed", 6: "icmpv6 type packet-too-big"}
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
    config["ALIMAIL"] = alimail_targets(values)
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
    # The host's own link-local address on each egress bridge, read fresh; None when absent.
    config["HOST_LL"] = {}
    for role in ("broker-egress", "tunnel-egress"):
        raw = (binding.get("link_local") or {}).get(role)
        if raw is not None:
            ll = ipaddress.IPv6Address(raw)
            if ll not in LINK_LOCAL:
                raise ValueError("host link-local address must be in fe80::/64")
            raw = str(ll)
        config["HOST_LL"][role] = raw
    for k in ("BROKER_EGRESS_GATEWAY6", "TUNNEL_EGRESS_GATEWAY6"):
        config[k] = str(ipaddress.IPv6Address(values[k]))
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


def solicited_node(addr):
    """RFC 4291 solicited-node multicast address of an IPv6 unicast address."""
    low = int(ipaddress.IPv6Address(addr)) & 0xFFFFFF
    return str(ipaddress.IPv6Address(int(ipaddress.IPv6Address("ff02::1:ff00:0")) | low))


def _nd(ns_src, target, na_dst, prefix, counter=""):
    """One resolution of `target`: the solicitation (from ns_src to the target's
    solicited-node group or the target itself) and its solicited advertisement
    (from the target back to ns_src). Hop limit 255 and code 0 are required."""
    lim = "ip6 hoplimit 255"
    return [
        f'{prefix} ip6 saddr {_set(ns_src)} ip6 daddr {_set([solicited_node(target), target])} {lim} '
        f'icmpv6 type nd-neighbor-solicit icmpv6 code 0 icmpv6 taddr {target} {counter}accept',
        f'{prefix} ip6 saddr {target} ip6 daddr {_set(na_dst)} {lim} '
        f'icmpv6 type nd-neighbor-advert icmpv6 code 0 icmpv6 taddr {target} {counter}accept',
    ]


def _bridge_nd(bridge, a, b):
    """Same-bridge resolution between two production endpoints, both ways. Only
    reaches the host forward hook when bridge-nf-call-ip6tables is 1."""
    where = f'  iifname "{bridge}" oifname "{bridge}"'
    counter = "counter name nd "
    return (_nd([a, str(LINK_LOCAL)], b, [a, str(LINK_LOCAL)], where, counter)
            + _nd([b, str(LINK_LOCAL)], a, [b, str(LINK_LOCAL)], where, counter))


def flows(config):
    """The allowed original-direction egress flows, one catalog for every ICMP
    error rule: (role, family, container egress address, exact target, l4, port).
    IPv6 has neither DNS nor mail egress. Mail is pinned to reviewed IPv4 pairs."""
    out = []
    families = [4] + ([6] if config["WAN6"] else [])
    for family in families:
        v = str(family)
        nonpublic = "!= " + _set(NON_PUBLIC4 if family == 4 else NON_PUBLIC6)
        out.append(("broker-egress", family, config["BROKER_EGRESS_IPV" + v], nonpublic, "tcp", 443))
        if config["EDGE_IPV" + v]:
            out.append(("tunnel-egress", family, config["CONNECTOR_EGRESS_IPV" + v], _set(config["EDGE_IPV" + v]), "tcp", 7844))
        if family == 4:
            for port, ips in config.get("ALIMAIL", {}).items():
                out.append(("broker-egress", 4, config["BROKER_EGRESS_IPV4"], _set(ips), "tcp", port))
            for l4 in ("udp", "tcp"):
                out.append(("broker-egress", 4, config["BROKER_EGRESS_IPV4"], config["RESOLVER_IPV4"], l4, 53))
                out.append(("tunnel-egress", 4, config["CONNECTOR_EGRESS_IPV4"], config["RESOLVER_IPV4"], l4, 53))
    return out


def _errors(iif, oif, family, egress, dst, l4, ports):
    """ICMP errors about an allowed original-direction flow, sent back toward
    the container: tied to the master conntrack's exact original tuple."""
    ip = "ip" if family == 4 else "ip6"
    proto = "icmp" if family == 4 else "ipv6-icmp"
    return [f'  iifname "{iif}" oifname "{oif}" {ip} daddr {egress} meta l4proto {proto} {ERRORS[family]} '
            f'ct state related ct direction reply ct original {ip} saddr {egress} ct original {ip} daddr {dst} '
            f'ct original protocol {l4} ct original proto-dst {ports} counter name icmp_error accept']


def forward_rules(config):
    """Ordered forward-chain rule bodies (policy drop is the caller's chain
    header). Uses the named counters in COUNTERS, which the table must declare."""
    b = config["BRIDGES"]
    inner, broker, tunnel = b["isolated"], b["broker-egress"], b["tunnel-egress"]
    lines = ["  ct state invalid counter name drop_other drop"]
    # The pinned IPv4 exceptions must precede the general SMTP drop. No
    # exception for other bridges, source addresses, IPv6 or arbitrary IPs.
    for port, ips in config.get("ALIMAIL", {}).items():
        lines += _pair(broker, config["WAN4"], 4, config["BROKER_EGRESS_IPV4"], _set(ips),
                       "tcp", port, "broker_alimail")
    lines.append(f"  tcp dport {SMTP_PORTS} counter name drop_smtp drop")
    for v in ("4", "6"):
        c, r, k, n = (config[x + "_IPV" + v] for x in ("CORE", "REDIS", "BROKER", "CONNECTOR"))
        lines += _pair(inner, inner, int(v), c, r, "tcp", 6379, "redis")
        lines += _pair(inner, inner, int(v), c, k, "tcp", 8088, "broker_api")
        lines += _pair(inner, inner, int(v), n, c, "tcp", 443, "origin")
    lines += _bridge_nd(inner, config["CORE_IPV6"], config["REDIS_IPV6"])
    lines += _bridge_nd(inner, config["CORE_IPV6"], config["BROKER_IPV6"])
    lines += _bridge_nd(inner, config["CONNECTOR_IPV6"], config["CORE_IPV6"])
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
    wan_of = {4: config["WAN4"], 6: config["WAN6"]}
    for role, family, egress, dst, l4, port in flows(config):
        lines += _errors(wan_of[family], b[role], family, egress, dst, l4, port)
    lines += ["  counter name drop_other drop"]
    return [l.strip() for l in lines]


def _counters(config):
    return COUNTERS + (("broker_alimail",) if config.get("ALIMAIL") else ())


def fragments(config):
    """For an integrator that owns one table: the counters to declare, the
    forward body (base chain, policy drop), and the bodies that must sit at the
    head of the host input and output chains, ahead of the container drop."""
    return {"counters": list(_counters(config)), "forward": forward_rules(config),
            "input_head": host_input(config), "output_head": host_output(config)}


def rules(config, replace=False):
    lines = (["delete table inet " + TABLE] if replace else []) + ["table inet " + TABLE + " {"]
    lines += [" counter " + name + " {}" for name in _counters(config)]
    lines += [" chain forward {", "  type filter hook forward priority filter - 5; policy drop;"]
    lines += ["  " + l for l in forward_rules(config)]
    lines += [" }", "}"]
    return "\n".join(lines) + "\n"


def _egress(config):
    """(role, bridge, egress IPv4, egress IPv6, IPv6 gateway, unused) per egress role."""
    b = config["BRIDGES"]
    out = []
    for role, prefix, host, ports in (("broker-egress", "BROKER_EGRESS", "BROKER_EGRESS", ()),
                                       ("tunnel-egress", "TUNNEL_EGRESS", "CONNECTOR_EGRESS", ())):
        out.append((role, b[role], config[host + "_IPV4"], config[host + "_IPV6"], config[prefix + "_GATEWAY6"], ports))
    return out


def host_input(config):
    """Rule bodies for the lean input chain, ahead of its container drop. IPv6
    ND only (needs an IPv6 WAN): a container resolving its gateway, and a
    container answering the host's solicitation. No TCP/UDP is accepted."""
    if not config["WAN6"]:
        return []
    rules_ = []
    for role, bridge, _, ep6, gw6, _ in _egress(config):
        host = [gw6] + ([config["HOST_LL"][role]] if config["HOST_LL"][role] else [])
        where = f'iifname "{bridge}"'
        solicit, _advert = _nd([ep6, str(LINK_LOCAL)], gw6, [], where)
        _solicit, advert = _nd(host, ep6, host, where)
        rules_ += [solicit.replace("accept", "counter accept"), advert.replace("accept", "counter accept")]
    return rules_


def host_output(config):
    """Rule bodies for the lean output chain: the host's ND answers and
    solicitations on the egress bridges, and the PMTU error the host sends
    back for an allowed original-direction flow when its WAN MTU is smaller."""
    rules_ = []
    for role, bridge, ep4, ep6, gw6, _ports in _egress(config):
        where = f'oifname "{bridge}"'
        if config["WAN6"]:
            host = [gw6] + ([config["HOST_LL"][role]] if config["HOST_LL"][role] else [])
            _solicit, advert = _nd([ep6, str(LINK_LOCAL)], gw6, [ep6, str(LINK_LOCAL)], where)
            solicit, _advert = _nd(host, ep6, [], where)
            rules_ += [solicit.replace("accept", "counter accept"), advert.replace("accept", "counter accept")]
        for flow_role, family, ep, dst, l4, port in flows(config):
            if flow_role != role:
                continue
            ip = "ip" if family == 4 else "ip6"
            proto = "icmp" if family == 4 else "ipv6-icmp"
            rules_.append(f'{where} {ip} daddr {ep} meta l4proto {proto} {HOST_ERRORS[family]} ct state related '
                          f'ct direction reply ct original {ip} saddr {ep} ct original {ip} daddr {dst} '
                          f'ct original protocol {l4} ct original proto-dst {port} counter accept')
    return rules_


def transaction(config, lean):
    """One atomic nft input: drop lean's forward chain, put the ND/PMTU control
    rules at the head of lean's input and output chains (ahead of the container
    drop), and add the production forward table. lean = {"table", "input",
    "output", "forward"} names of the reviewed lean inet table and chains."""
    names = {k: lean[k] for k in ("table", "input", "output", "forward")}
    if not all(isinstance(v, str) and CHAIN.fullmatch(v) for v in names.values()) or names["table"] == TABLE:
        raise ValueError("exact lean table/chain names required")
    t = "inet " + names["table"]
    lines = [f"flush chain {t} {names['forward']}", f"delete chain {t} {names['forward']}"]
    # insert puts a rule at the head, so insert in reverse to keep the listed order.
    for chain, body in ((names["input"], host_input(config)), (names["output"], host_output(config))):
        lines += [f"insert rule {t} {chain} {rule}" for rule in reversed(body)]
    return "\n".join(lines) + "\n" + rules(config)


def parts(config):
    """Same content as fragments(), keyed for the lean renderer's four slots:
    counters, and ordered rule bodies for input (head), output (head), forward."""
    f = fragments(config)
    return {"counters": f["counters"], "input": f["input_head"], "output": f["output_head"], "forward": f["forward"]}
