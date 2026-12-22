#!/usr/bin/env python3
"""Run the reviewed broker without its local UI reverse proxy.

The local profile's server.main() also serves the loopback UI on port 80;
production has no published UI, so only the 8088 broker API runs here, and
only after the broker guard is attested for this namespace.
Okwhip modification, 2026-11-30.
"""
import ipaddress
import json
import os
from pathlib import Path
import sys

sys.path.insert(0, "/opt/billionmail/production")
sys.path.insert(0, "/opt/billionmail/local-ai/broker")
from attest import guard  # noqa: E402


def main():
    guard("broker")
    import server

    token = server.secret(os.environ.get("BILLIONMAIL_AI_BROKER_TOKEN_FILE"))
    catalog = json.loads(Path(os.environ["BILLIONMAIL_AI_PROVIDER_CATALOG"]).read_text())
    core_ips = set(os.environ.get("BILLIONMAIL_AI_BROKER_CORE_IPS", "").split(","))
    if len(core_ips) != 2 or any(not ipaddress.ip_address(ip).is_private for ip in core_ips):
        raise ValueError("exact private core addresses required")
    alimail = (os.environ.get("BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED") == "true" and
               os.environ.get("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") == "true")
    amanda = os.environ.get("BILLIONMAIL_OKWHIP_AMANDA_ENABLED", "false")
    if (os.getenv("BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED", "false") not in ("true", "false") or
            (os.getenv("BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED") == "true" and amanda != "true") or
            any(name in os.environ for name in ("BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD_FILE",
                                                "BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD"))):
        raise ValueError("invalid DirectMail broker profile")
    if (amanda not in ("false", "true") or (amanda == "true" and not alimail) or
            "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED" in os.environ):
        raise ValueError("invalid production AliMail broker mode")
    with server.BrokerServer(("::", 8088), server.Handler) as api:
        api.daemon_threads = True
        api.token, api.catalog, api.core_ips = token, catalog, core_ips
        if alimail:
            # Both modes require the same reviewed AliMail addresses. The
            # submission route has a separate signature and never enables Gmail.
            from outreach_smtp import configured
            api.workspace = configured(server.secret, token, verification_only=amanda == "false",
                                       pinned_submission=amanda == "true")
        api.serve_forever()


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("Production broker startup refused: " + str(error), file=sys.stderr)
        sys.exit(1)
