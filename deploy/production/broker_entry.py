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
    import server  # the reviewed broker module, unchanged

    token = server.secret(os.environ.get("BILLIONMAIL_AI_BROKER_TOKEN_FILE"))
    catalog = json.loads(Path(os.environ["BILLIONMAIL_AI_PROVIDER_CATALOG"]).read_text())
    core_ips = set(os.environ.get("BILLIONMAIL_AI_BROKER_CORE_IPS", "").split(","))
    if len(core_ips) != 2 or any(not ipaddress.ip_address(ip).is_private for ip in core_ips):
        raise ValueError("exact private core addresses required")
    with server.BrokerServer(("::", 8088), server.Handler) as api:
        api.daemon_threads = True
        api.token, api.catalog, api.core_ips = token, catalog, core_ips
        api.serve_forever()


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("Production broker startup refused: " + str(error), file=sys.stderr)
        sys.exit(1)
