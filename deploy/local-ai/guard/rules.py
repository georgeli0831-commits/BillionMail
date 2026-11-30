"""Pure, narrowly scoped console namespace policy; no host firewall use."""
import ipaddress
import json

TABLE = "okwhip_local_ai_guard"
COUNTERS = ("http_in", "http_reply", "redis_out", "redis_reply", "broker_out", "broker_reply", "nd_in", "nd_out",
            "in_tcp4_drop", "in_tcp6_drop", "in_other_drop", "out_tcp4_drop", "out_tcp6_drop",
            "out_udp4_drop", "out_udp6_drop", "out_other_drop", "forward_drop")


def configuration(env):
    result = {}
    for key, version in (("CONSOLE_IPV4", 4), ("REDIS_IPV4", 4), ("CONSOLE_IPV6", 6), ("REDIS_IPV6", 6), ("BROKER_IPV4", 4), ("BROKER_IPV6", 6)):
        address = ipaddress.ip_address(env[key])
        if address.version != version or not address.is_private or address.is_loopback or address.is_link_local or address.is_unspecified or address.is_reserved or address.is_multicast:
            raise ValueError("invalid console address: " + key)
        if version == 6 and address not in ipaddress.ip_network("fc00::/7"):
            raise ValueError("IPv6 must be ULA")
        if version == 4 and not any(address in ipaddress.ip_network(prefix) for prefix in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
            raise ValueError("IPv4 must be RFC1918")
        result[key] = str(address)
    if any(len({result[p+v] for p in ("CONSOLE_IPV", "REDIS_IPV", "BROKER_IPV")}) != 3 for v in ("4", "6")):
        raise ValueError("console, redis and broker addresses must differ")
    result["BROKER_PORT"] = 8088
    return result


def rules(config, replace=False):
    redis4, redis6 = config["REDIS_IPV4"], config["REDIS_IPV6"]
    broker4, broker6 = config["BROKER_IPV4"], config["BROKER_IPV6"]
    lines = (["delete table inet " + TABLE] if replace else []) + ["table inet " + TABLE + " {"]
    lines += [" counter " + name + " {}" for name in COUNTERS]
    lines += [" chain input {", "  type filter hook input priority -10; policy drop;",
              '  iifname "lo" ip saddr 127.0.0.1 ip daddr 127.0.0.1 accept',
              '  iifname "lo" ip6 saddr ::1 ip6 daddr ::1 accept', "  ct state invalid drop",
              '  iifname "eth0" tcp dport 80 ct state { new, established } ct direction original counter name http_in accept',
              f'  iifname "eth0" ip saddr {redis4} tcp sport 6379 ct state established ct direction reply counter name redis_reply accept',
              f'  iifname "eth0" ip6 saddr {redis6} tcp sport 6379 ct state established ct direction reply counter name redis_reply accept',
              f'  iifname "eth0" ip saddr {broker4} tcp sport 8088 ct state established ct direction reply counter name broker_reply accept',
              f'  iifname "eth0" ip6 saddr {broker6} tcp sport 8088 ct state established ct direction reply counter name broker_reply accept',
              '  iifname "eth0" ip6 hoplimit 255 icmpv6 type { nd-neighbor-solicit, nd-neighbor-advert } icmpv6 code 0 counter name nd_in accept',
              '  ct state related icmp type { destination-unreachable, time-exceeded, parameter-problem } accept',
              '  ct state related icmpv6 type { destination-unreachable, packet-too-big, time-exceeded, parameter-problem } accept',
              '  meta nfproto ipv4 meta l4proto tcp counter name in_tcp4_drop drop',
              '  meta nfproto ipv6 meta l4proto tcp counter name in_tcp6_drop drop', '  counter name in_other_drop drop', ' }',
              ' chain output {', '  type filter hook output priority -10; policy drop;',
              '  oifname "lo" ip saddr 127.0.0.1 ip daddr 127.0.0.1 accept',
              '  oifname "lo" ip6 saddr ::1 ip6 daddr ::1 accept', '  ct state invalid drop',
              f'  oifname "eth0" ip daddr {redis4} tcp dport 6379 ct state {{ new, established }} ct direction original counter name redis_out accept',
              f'  oifname "eth0" ip6 daddr {redis6} tcp dport 6379 ct state {{ new, established }} ct direction original counter name redis_out accept',
              f'  oifname "eth0" ip daddr {broker4} tcp dport 8088 ct state {{ new, established }} ct direction original counter name broker_out accept',
              f'  oifname "eth0" ip6 daddr {broker6} tcp dport 8088 ct state {{ new, established }} ct direction original counter name broker_out accept',
              '  oifname "eth0" tcp sport 80 ct state established ct direction reply counter name http_reply accept',
              '  oifname "eth0" ip6 hoplimit 255 icmpv6 type { nd-neighbor-solicit, nd-neighbor-advert } icmpv6 code 0 counter name nd_out accept',
              '  ct state related icmp type { destination-unreachable, time-exceeded, parameter-problem } accept',
              '  ct state related icmpv6 type { destination-unreachable, packet-too-big, time-exceeded, parameter-problem } accept',
              '  meta nfproto ipv4 meta l4proto tcp counter name out_tcp4_drop drop',
              '  meta nfproto ipv6 meta l4proto tcp counter name out_tcp6_drop drop',
              '  meta nfproto ipv4 meta l4proto udp counter name out_udp4_drop drop',
              '  meta nfproto ipv6 meta l4proto udp counter name out_udp6_drop drop',
              '  counter name out_other_drop drop', ' }', ' chain forward {',
              '  type filter hook forward priority -10; policy drop;', '  counter name forward_drop drop', ' }', '}']
    return "\n".join(lines) + "\n"


def semantic(value):
    if isinstance(value, list):
        return [semantic(item) for item in value if not (isinstance(item, dict) and "metainfo" in item)]
    if isinstance(value, dict):
        return {key: semantic(item) for key, item in value.items() if key not in {"handle", "index", "packets", "bytes"}}
    return value


def canonical(value):
    return json.dumps(semantic(value), sort_keys=True, separators=(",", ":")).encode()
