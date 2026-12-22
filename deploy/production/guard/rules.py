"""Pure per-namespace nftables policy for the production profile.

Three roles share this file, each installed only inside its own container
network namespace (never the host firewall):

- core:      the BillionMail core namespace. Inbound only HTTPS from the
             connector; outbound only Redis and the broker. No other egress.
- broker:    the provider broker. Inbound only from core to 8088; outbound
             TCP 443 to public addresses and DNS to one fixed resolver.
             AliMail opt-in adds reviewed IPv4 and protocol-specific pairs only.
- connector: cloudflared. Outbound only to core:443, TCP 7844 to the reviewed
             Cloudflare edge addresses and DNS to one fixed resolver.

Okwhip modification, 2026-11-30.
"""
import ipaddress
import json

TABLE = "okwhip_production_guard"
POLICY = "production-v1"
ROLES = ("core", "broker", "connector")
BROKER_PORT = 8088
EDGE_PORT = 7844

# Never reachable from the broker even on 443; the broker code also refuses them.
NON_PUBLIC4 = ("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
               "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16",
               "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4",
               "240.0.0.0/4")
NON_PUBLIC6 = ("::/127", "::ffff:0:0/96", "64:ff9b::/96", "100::/64", "2001:db8::/32",
               "fc00::/7", "fe80::/10", "ff00::/8")

COUNTERS = {
    "core": ("https_in", "https_reply", "redis_out", "redis_reply", "broker_out", "broker_reply"),
    "broker": ("api_in", "api_reply", "https_out", "https_reply", "dns_out", "dns_reply"),
    "connector": ("origin_out", "origin_reply", "edge_out", "edge_reply", "dns_out", "dns_reply"),
}
DROPS = ("nd_in", "nd_out", "in_tcp4_drop", "in_tcp6_drop", "in_other_drop", "out_tcp4_drop",
         "out_tcp6_drop", "out_udp4_drop", "out_udp6_drop", "out_other_drop", "forward_drop")


def _address(value, version, private=True):
    address = ipaddress.ip_address(value)
    if address.version != version or address.is_loopback or address.is_link_local or address.is_unspecified or address.is_multicast:
        raise ValueError("invalid address")
    if private:
        if version == 6 and address not in ipaddress.ip_network("fc00::/7"):
            raise ValueError("internal IPv6 must be ULA")
        if version == 4 and not any(address in ipaddress.ip_network(p) for p in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
            raise ValueError("internal IPv4 must be RFC1918")
    elif not address.is_global:
        raise ValueError("public address required")
    return str(address)


def _public_networks(raw, version):
    """Comma-separated reviewed public addresses or prefixes (edge list)."""
    items = []
    for part in (raw or "").split(","):
        part = part.strip()
        if not part:
            continue
        network = ipaddress.ip_network(part, strict=True)
        minimum = 24 if version == 4 else 48
        if network.version != version or network.prefixlen < minimum or not network.network_address.is_global:
            raise ValueError("edge targets must be reviewed public addresses or narrow prefixes")
        items.append(str(network))
    if len(items) != len(set(items)) or len(items) > 64:
        raise ValueError("duplicate or excessive edge targets")
    return items


def alimail_targets(env):
    """Optional, operator-reviewed public IPv4 literals, pinned per service.

    No resolution occurs while rendering the policy. The broker also checks
    its live DNS answers against the same per-port lists when dialing.
    """
    switches = (env.get("BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED", "false"),
                env.get("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "false"))
    fields = [(465, "ALIMAIL_SMTP_IPV4"), (993, "ALIMAIL_IMAP_IPV4")]
    dm = env.get("BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED", "false")
    if dm == "true":
        if switches != ("true", "true"):
            raise ValueError("DirectMail requires the dedicated mail broker")
        fields.append((465, "DIRECTMAIL_SMTP_IPV4"))
    elif dm != "false" or env.get("DIRECTMAIL_SMTP_IPV4"):
        raise ValueError("incomplete DirectMail opt-in")
    if switches == ("false", "false") and all(env.get(key, "") == "" for _, key in fields):
        return {}
    if switches != ("true", "true"):
        raise ValueError("incomplete AliMail network opt-in")
    denied = [ipaddress.ip_network(p) for p in NON_PUBLIC4 + (
        "168.63.129.16/32", "192.31.196.0/24", "192.52.193.0/24", "192.88.99.0/24", "192.175.48.0/24")]
    result = {}
    for port, key in fields:
        raw = env.get(key)
        if not isinstance(raw, str) or not raw or len(raw) > 255:
            raise ValueError("reviewed AliMail IPv4 list required")
        items = raw.split(",")
        if len(items) > 16 or len(items) != len(set(items)):
            raise ValueError("duplicate or excessive AliMail addresses")
        for literal in items:
            ip = ipaddress.IPv4Address(literal)
            if str(ip) != literal or not ip.is_global or any(ip in prefix for prefix in denied):
                raise ValueError("exact public AliMail IPv4 required")
        # The packet filters union only the two SMTP lists. The broker
        # additionally enforces distinct per-route DNS and pin sets.
        if set(result.get(port, [])) & set(items):
            raise ValueError("DirectMail and AliMail SMTP pins must be disjoint")
        result.setdefault(port, []).extend(items)
    return result


def configuration(env, role):
    if role not in ROLES:
        raise ValueError("unknown guard role")
    result = {"ROLE": role}
    for key in ("CORE", "REDIS", "BROKER", "CONNECTOR"):
        result[key + "_IPV4"] = _address(env[key + "_IPV4"], 4)
        result[key + "_IPV6"] = _address(env[key + "_IPV6"], 6)
    for version in ("4", "6"):
        if len({result[k + "_IPV" + version] for k in ("CORE", "REDIS", "BROKER", "CONNECTOR")}) != 4:
            raise ValueError("internal addresses must differ")
    if role in ("broker", "connector"):
        prefix = role.upper()
        result["EGRESS_IPV4"] = _address(env[prefix + "_EGRESS_IPV4"], 4)
        result["EGRESS_IPV6"] = _address(env[prefix + "_EGRESS_IPV6"], 6)
        resolver = ipaddress.ip_address(env["RESOLVER_IPV4"])
        if resolver.version != 4 or resolver.is_loopback or resolver.is_unspecified or resolver.is_multicast or resolver.is_link_local:
            raise ValueError("one explicit IPv4 resolver required")
        result["RESOLVER_IPV4"] = str(resolver)
    if role == "broker":
        result["ALIMAIL"] = alimail_targets(env)
    if role == "connector":
        result["EDGE_IPV4"] = _public_networks(env.get("EDGE_IPV4", ""), 4)
        result["EDGE_IPV6"] = _public_networks(env.get("EDGE_IPV6", ""), 6)
        if not result["EDGE_IPV4"]:
            raise ValueError("reviewed Cloudflare edge IPv4 targets required")
    return result


def _set(values):
    return "{ " + ", ".join(values) + " }"


def _common_head(role, mail):
    lines = ["table inet " + TABLE + " {"]
    extra = ("alimail_out", "alimail_reply") if mail else ()
    lines += [" counter " + name + " {}" for name in COUNTERS[role] + extra + DROPS]
    lines += [" chain input {", "  type filter hook input priority -10; policy drop;",
              '  iifname "lo" ip saddr 127.0.0.0/8 ip daddr 127.0.0.0/8 accept',
              '  iifname "lo" ip6 saddr ::1 ip6 daddr ::1 accept', "  ct state invalid drop"]
    return lines


def _nd(direction, names):
    counter = "nd_in" if direction == "in" else "nd_out"
    key = "iifname" if direction == "in" else "oifname"
    return [f'  {key} {_set(chr(34) + n + chr(34) for n in names)} ip6 hoplimit 255 icmpv6 type {{ nd-neighbor-solicit, nd-neighbor-advert }} icmpv6 code 0 counter name {counter} accept',
            '  ct state related icmp type { destination-unreachable, time-exceeded, parameter-problem } accept',
            '  ct state related icmpv6 type { destination-unreachable, packet-too-big, time-exceeded, parameter-problem } accept']


def _tail_in():
    return ['  meta nfproto ipv4 meta l4proto tcp counter name in_tcp4_drop drop',
            '  meta nfproto ipv6 meta l4proto tcp counter name in_tcp6_drop drop',
            '  counter name in_other_drop drop', ' }']


def _out_head():
    return [' chain output {', '  type filter hook output priority -10; policy drop;',
            '  oifname "lo" ip saddr 127.0.0.0/8 ip daddr 127.0.0.0/8 accept',
            '  oifname "lo" ip6 saddr ::1 ip6 daddr ::1 accept', '  ct state invalid drop']


def _tail_out():
    return ['  meta nfproto ipv4 meta l4proto tcp counter name out_tcp4_drop drop',
            '  meta nfproto ipv6 meta l4proto tcp counter name out_tcp6_drop drop',
            '  meta nfproto ipv4 meta l4proto udp counter name out_udp4_drop drop',
            '  meta nfproto ipv6 meta l4proto udp counter name out_udp6_drop drop',
            '  counter name out_other_drop drop', ' }', ' chain forward {',
            '  type filter hook forward priority -10; policy drop;', '  counter name forward_drop drop', ' }', '}']


def rules(config, interfaces, replace=False):
    """interfaces: {'internal': name} plus {'egress': name} for broker/connector."""
    role = config["ROLE"]
    inner = interfaces["internal"]
    names = [inner] + ([interfaces["egress"]] if role != "core" else [])
    c4, c6 = config["CORE_IPV4"], config["CORE_IPV6"]
    mail = config.get("ALIMAIL", {}) if role == "broker" else {}
    lines = (["delete table inet " + TABLE] if replace else []) + _common_head(role, mail)
    original = "ct direction original"
    reply = "ct state established ct direction reply"
    if role == "core":
        r4, r6, b4, b6 = config["REDIS_IPV4"], config["REDIS_IPV6"], config["BROKER_IPV4"], config["BROKER_IPV6"]
        n4, n6 = config["CONNECTOR_IPV4"], config["CONNECTOR_IPV6"]
        lines += [
            f'  iifname "{inner}" ip saddr {n4} ip daddr {c4} tcp dport 443 ct state {{ new, established }} {original} counter name https_in accept',
            f'  iifname "{inner}" ip6 saddr {n6} ip6 daddr {c6} tcp dport 443 ct state {{ new, established }} {original} counter name https_in accept',
            f'  iifname "{inner}" ip saddr {r4} tcp sport 6379 {reply} counter name redis_reply accept',
            f'  iifname "{inner}" ip6 saddr {r6} tcp sport 6379 {reply} counter name redis_reply accept',
            f'  iifname "{inner}" ip saddr {b4} tcp sport {BROKER_PORT} {reply} counter name broker_reply accept',
            f'  iifname "{inner}" ip6 saddr {b6} tcp sport {BROKER_PORT} {reply} counter name broker_reply accept',
        ] + _nd("in", names) + _tail_in() + _out_head() + [
            f'  oifname "{inner}" ip daddr {r4} tcp dport 6379 ct state {{ new, established }} {original} counter name redis_out accept',
            f'  oifname "{inner}" ip6 daddr {r6} tcp dport 6379 ct state {{ new, established }} {original} counter name redis_out accept',
            f'  oifname "{inner}" ip daddr {b4} tcp dport {BROKER_PORT} ct state {{ new, established }} {original} counter name broker_out accept',
            f'  oifname "{inner}" ip6 daddr {b6} tcp dport {BROKER_PORT} ct state {{ new, established }} {original} counter name broker_out accept',
            f'  oifname "{inner}" ip daddr {n4} tcp sport 443 {reply} counter name https_reply accept',
            f'  oifname "{inner}" ip6 daddr {n6} tcp sport 443 {reply} counter name https_reply accept',
        ] + _nd("out", names) + _tail_out()
    elif role == "broker":
        egress = interfaces["egress"]
        resolver = config["RESOLVER_IPV4"]
        local = config["EGRESS_IPV4"]
        mail_in = [f'  iifname "{egress}" ip saddr {_set(ips)} ip daddr {local} tcp sport {port} '
                   f'{reply} counter name alimail_reply accept' for port, ips in mail.items()]
        mail_out = [f'  oifname "{egress}" ip saddr {local} ip daddr {_set(ips)} tcp dport {port} '
                    f'ct state {{ new, established }} {original} counter name alimail_out accept'
                    for port, ips in mail.items()]
        lines += [
            f'  iifname "{inner}" ip saddr {c4} tcp dport {BROKER_PORT} ct state {{ new, established }} {original} counter name api_in accept',
            f'  iifname "{inner}" ip6 saddr {c6} tcp dport {BROKER_PORT} ct state {{ new, established }} {original} counter name api_in accept',
            f'  iifname "{egress}" tcp sport 443 {reply} counter name https_reply accept',
            f'  iifname "{egress}" ip saddr {resolver} meta l4proto {{ tcp, udp }} th sport 53 {reply} counter name dns_reply accept',
        ] + mail_in + _nd("in", names) + _tail_in() + _out_head() + [
            f'  oifname "{inner}" ip daddr {c4} tcp sport {BROKER_PORT} {reply} counter name api_reply accept',
            f'  oifname "{inner}" ip6 daddr {c6} tcp sport {BROKER_PORT} {reply} counter name api_reply accept',
            f'  oifname "{egress}" ip daddr {resolver} meta l4proto {{ tcp, udp }} th dport 53 ct state {{ new, established }} {original} counter name dns_out accept',
            f'  oifname "{egress}" ip daddr != {_set(NON_PUBLIC4)} tcp dport 443 ct state {{ new, established }} {original} counter name https_out accept',
            f'  oifname "{egress}" ip6 daddr != {_set(NON_PUBLIC6)} tcp dport 443 ct state {{ new, established }} {original} counter name https_out accept',
        ] + mail_out + _nd("out", names) + _tail_out()
    else:
        egress = interfaces["egress"]
        resolver = config["RESOLVER_IPV4"]
        edge4, edge6 = config["EDGE_IPV4"], config["EDGE_IPV6"]
        lines += [
            f'  iifname "{inner}" ip saddr {c4} tcp sport 443 {reply} counter name origin_reply accept',
            f'  iifname "{inner}" ip6 saddr {c6} tcp sport 443 {reply} counter name origin_reply accept',
            f'  iifname "{egress}" ip saddr {_set(edge4)} tcp sport {EDGE_PORT} {reply} counter name edge_reply accept',
        ] + ([f'  iifname "{egress}" ip6 saddr {_set(edge6)} tcp sport {EDGE_PORT} {reply} counter name edge_reply accept'] if edge6 else []) + [
            f'  iifname "{egress}" ip saddr {resolver} meta l4proto {{ tcp, udp }} th sport 53 {reply} counter name dns_reply accept',
        ] + _nd("in", names) + _tail_in() + _out_head() + [
            f'  oifname "{inner}" ip daddr {c4} tcp dport 443 ct state {{ new, established }} {original} counter name origin_out accept',
            f'  oifname "{inner}" ip6 daddr {c6} tcp dport 443 ct state {{ new, established }} {original} counter name origin_out accept',
            f'  oifname "{egress}" ip daddr {_set(edge4)} tcp dport {EDGE_PORT} ct state {{ new, established }} {original} counter name edge_out accept',
        ] + ([f'  oifname "{egress}" ip6 daddr {_set(edge6)} tcp dport {EDGE_PORT} ct state {{ new, established }} {original} counter name edge_out accept'] if edge6 else []) + [
            f'  oifname "{egress}" ip daddr {resolver} meta l4proto {{ tcp, udp }} th dport 53 ct state {{ new, established }} {original} counter name dns_out accept',
        ] + _nd("out", names) + _tail_out()
    return "\n".join(lines) + "\n"


def semantic(value):
    if isinstance(value, list):
        return [semantic(item) for item in value if not (isinstance(item, dict) and "metainfo" in item)]
    if isinstance(value, dict):
        return {key: semantic(item) for key, item in value.items() if key not in {"handle", "index", "packets", "bytes"}}
    return value


def canonical(value):
    return json.dumps(semantic(value), sort_keys=True, separators=(",", ":")).encode()
