#!/usr/bin/env python3
"""Offline check of the remote Cloudflare objects against this profile.

It never calls Cloudflare. Root exports two JSON documents with read-only
API calls and passes them here before the URL is announced:

  tunnel.json  GET /accounts/{account}/cfd_tunnel/{tunnel}/configurations
  access.json  GET /accounts/{account}/access/apps

Usage: check_remote.py /absolute/state tunnel.json access.json
Okwhip modification, 2026-11-30.
"""
import json
import sys
from pathlib import Path

import state as profile

CA_POOL = "/etc/cloudflared/origin-ca.pem"
ACCESS_PATHS = ("/api/okwhip/auth/cf/login", "/api/okwhip/auth/cf/bind")
ORIGIN_KEYS = {"originServerName", "caPool", "noTLSVerify", "connectTimeout", "tlsTimeout",
               "keepAliveTimeout", "keepAliveConnections", "tcpKeepAlive", "http2Origin", "httpHostHeader"}


def fail(message):
    raise ValueError(message)


def unwrap(document):
    if isinstance(document, dict) and "result" in document:
        document = document["result"]
    return document


def check_tunnel(document, values):
    """Exactly one hostname rule to core over verified HTTPS, then 404."""
    config = unwrap(document)
    config = config.get("config", config) if isinstance(config, dict) else fail("tunnel configuration object required")
    host = values["CONSOLE_HOST"]
    if set(config) - {"ingress", "warp-routing", "originRequest"}:
        fail("unexpected tunnel configuration keys")
    if (config.get("warp-routing") or {}).get("enabled"):
        fail("private network routing must stay disabled")
    if config.get("originRequest"):
        fail("tunnel-wide origin settings refused; set them on the console rule")
    ingress = config.get("ingress")
    if not isinstance(ingress, list) or len(ingress) != 2:
        fail("exactly the console rule and the catch-all are allowed")
    rule, last = ingress
    if set(rule) - {"hostname", "service", "originRequest"} or rule.get("hostname") != host:
        fail("first rule must be the exact console host with no path")
    if rule.get("service") != "https://" + values["CORE_IPV4"] + ":443":
        fail("console must go to core over HTTPS at its fixed internal address")
    origin = rule.get("originRequest") or {}
    if set(origin) - ORIGIN_KEYS:
        fail("unreviewed origin settings refused (no proxy, bastion or access block)")
    if origin.get("noTLSVerify") not in (None, False):
        fail("origin TLS verification must stay on")
    if origin.get("originServerName") != host or origin.get("caPool") != CA_POOL:
        fail("origin must be verified by the console host name against the mounted origin CA")
    if origin.get("httpHostHeader") not in (None, host):
        fail("host header must stay the console host")
    if set(last) != {"service"} or last["service"] != "http_status:404":
        fail("catch-all must return 404")


def _host_and_path(uri):
    host, _, path = uri.strip().partition("/")
    return host.lower(), "/" + path if path else ""


def _covers(pattern, host):
    if pattern == host:
        return True
    if pattern.startswith("*."):
        return host.endswith(pattern[1:])
    return pattern == "*"


def _destinations(app):
    found = [d.get("uri", "") for d in app.get("destinations") or [] if d.get("type", "public") == "public"]
    found += list(app.get("self_hosted_domains") or [])
    if app.get("domain"):
        found.append(app["domain"])
    return {x for x in found if x}


def check_access(document, values):
    """Access may cover only the two sign-in paths, so password login stays direct."""
    apps = unwrap(document)
    if not isinstance(apps, list):
        fail("Access application list required")
    host = values["CONSOLE_HOST"]
    aud = values.get("BILLIONMAIL_OKWHIP_ACCESS_AUD")
    covering = []
    for app in apps:
        touched = {d for d in _destinations(app) if _covers(_host_and_path(d)[0], host)}
        if not touched:
            continue
        paths = {_host_and_path(d)[1] for d in touched}
        if {h for h, _ in map(_host_and_path, touched)} != {host} or not paths <= set(ACCESS_PATHS):
            fail("an Access application covers the console beyond the two sign-in paths; password login would be blocked")
        covering.append((app, paths))
    if not aud:
        if covering:
            fail("Access application exists but core has no Access AUD configured")
        return
    if len(covering) != 1 or covering[0][1] != set(ACCESS_PATHS):
        fail("exactly one Access application must cover both sign-in paths")
    app = covering[0][0]
    if app.get("type") != "self_hosted" or str(app.get("aud", "")).lower() != aud:
        fail("Access application must be self-hosted with the AUD configured in core")


def main():
    if len(sys.argv) != 4:
        raise ValueError("usage: check_remote.py /absolute/state tunnel.json access.json")
    values, _ = profile.load(Path(sys.argv[1]), check_owner_files=False)
    check_tunnel(json.loads(Path(sys.argv[2]).read_text()), values)
    check_access(json.loads(Path(sys.argv[3]).read_text()), values)
    print("Remote tunnel ingress and Access applications match the production profile.")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("Remote configuration refused: " + str(error), file=sys.stderr)
        sys.exit(1)
