#!/usr/bin/env python3
"""Attest the core guard and the production origin material, then exec core.

Okwhip modification, 2026-11-30.
"""
import os
import sys
from pathlib import Path

sys.path.insert(0, "/opt/billionmail/production")
from attest import guard, private  # noqa: E402

FIXED = {
    "BILLIONMAIL_MAIL_DELIVERY_ENABLED": "false",
    "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED": "true",
    "BILLIONMAIL_AI_BROKER_TOKEN_FILE": "/run/secrets/ai-broker-token",
    "BILLIONMAIL_AI_MASTER_KEY_FILE": "/run/secrets/ai-master-key",
    "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE": "production-v1",
    "BILLIONMAIL_OKWHIP_BM4_ENABLED": "true",
    "BILLIONMAIL_OKWHIP_ADMIN_PASSWORD_FILE": "/run/secrets/okwhip-admin/initial-password",
}

try:
    for key, value in FIXED.items():
        if os.getenv(key) != value:
            raise ValueError("fixed production safety environment changed")
    if os.getenv("ADMIN_PASSWORD") is not None:
        raise ValueError("administrator password must come from the owner file, not the environment")
    if os.getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "false") != "false":
        raise ValueError("MCP is not part of production v1")
    if not os.getenv("BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS") or not os.getenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "").startswith("https://"):
        raise ValueError("exact HTTPS console origin and connector trust required")
    ready = guard("core")
    if os.getenv("BILLIONMAIL_AI_BROKER_URL") != "http://" + ready["broker_ipv4"] + ":8088":
        raise ValueError("guard broker mismatch")
    private(Path("/run/secrets/ai-broker-token"), 64, b"[0-9a-f]{64}")
    private(Path("/run/secrets/ai-master-key"), 32)
    # Origin certificate pair is mounted read-only; nothing may regenerate it.
    for name in ("cert.pem", "key.pem"):
        item = Path("/etc/ssl/mail") / name
        if item.is_symlink() or not item.is_file():
            raise ValueError("origin certificate pair required")
    private(Path("/etc/ssl/mail/key.pem"))
    os.umask(0o077)
    for path in ("/opt/billionmail/conf", "/opt/billionmail/conf/supplier", "/opt/billionmail/conf/supplier/template",
                 "/opt/billionmail/conf/chat", "/opt/billionmail/conf/askai", "/opt/billionmail/conf/tokens_cache",
                 "/opt/billionmail/core/data", "/opt/billionmail/core/logs", "/opt/billionmail/core/template"):
        target = Path(path)
        if target.is_symlink():
            raise ValueError("private directory symlink refused")
        target.mkdir(parents=True, exist_ok=True)
        target.chmod(0o700)
    os.chdir("/opt/billionmail/core")
    os.execv("/opt/billionmail/core/billionmail", ["/opt/billionmail/core/billionmail"])
except Exception as error:
    print("Production core startup refused: " + str(error), file=sys.stderr)
    sys.exit(1)
