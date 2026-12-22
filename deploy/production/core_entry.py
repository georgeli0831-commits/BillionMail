#!/usr/bin/env python3
"""Attest the core guard and the production origin material, then exec core.

Okwhip modification, 2026-11-30.
"""
import base64
import mmap
import os
import re
import sys
from pathlib import Path

if __name__ == "__main__":
    sys.path.insert(0, "/opt/billionmail/production")
from attest import guard, private  # noqa: E402

AMANDA = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
AMANDA_REVISION = "BILLIONMAIL_OKWHIP_AMANDA_REVISION"
AMANDA_OWNER = "BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID"
AMANDA_TEST = "BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE"
AMANDA_HOST = "console.okwhipwholesale.com"
DIRECTMAIL = "BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED"
DM_PASSWORD_FILE = "BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD_FILE"
DM_SECRET = "directmail-smtp-password"
CORE_BINARY = Path("/opt/billionmail/core/billionmail")
AB_SCOPE = "OKWHIP_AB_TEST_RECIPIENTS"

FIXED = {
    "BILLIONMAIL_MAIL_DELIVERY_ENABLED": "false",
    "BILLIONMAIL_MAIL_HTTPS_PERMITTED": "true",
    "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED": "true",
    "BILLIONMAIL_AI_BROKER_TOKEN_FILE": "/run/secrets/ai-broker-token",
    "BILLIONMAIL_AI_MASTER_KEY_FILE": "/run/secrets/ai-master-key",
    "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE": "production-v1",
    "BILLIONMAIL_OKWHIP_BM4_ENABLED": "true",
    "BILLIONMAIL_OKWHIP_ADMIN_PASSWORD_FILE": "/run/secrets/okwhip-admin/initial-password",
}


def outreach_key(directory, ai_token, ai_master):
    """Validate provisioned files on the host and again inside the core."""
    raw = private(directory / "outreach-key", 44, b"[A-Za-z0-9+/]{43}=", mode=0o600)
    token = private(directory / "outreach-broker-token", 64, b"[0-9a-f]{64}", mode=0o600)
    key = base64.b64decode(raw, validate=True)
    values = {key, bytes.fromhex(token.decode("ascii")), ai_master, bytes.fromhex(ai_token.decode("ascii"))}
    if len(key) != 32 or base64.b64encode(key) != raw or bytes(32) in values or len(values) != 4:
        raise ValueError("independent canonical AliMail secrets required")
    return raw.decode("ascii")


def directmail_secret(directory):
    # No inline password, secrets in logs or shared broker credentials.
    path = directory / DM_SECRET
    if path.lstat().st_size > 65:
        raise ValueError("invalid DirectMail password file")
    password = private(path, pattern=rb"[!-~]{8,64}\n?", mode=0o600).rstrip(b"\n")
    for other in ("ai-broker-token", "ai-master-key", "outreach-key", "outreach-broker-token"):
        if password == (directory / other).read_bytes().rstrip(b"\n"):
            raise ValueError("independent DirectMail password required")
    return str(path)


def amanda_mode(values):
    """Check the same mail scope on the host and before releasing core secrets."""
    enabled = values.get(AMANDA, "false")
    dm = values.get(DIRECTMAIL, "false")
    if (dm not in ("true", "false") or (dm == "true") != bool(values.get("DIRECTMAIL_SMTP_IPV4")) or
            (dm == "true" and (enabled != "true" or values.get(AMANDA_TEST))) or
            DM_PASSWORD_FILE in values or "BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD" in values):
        raise ValueError("DirectMail requires a dedicated password file and production Amanda profile")
    if enabled == "false":
        if AMANDA_OWNER in values or AMANDA_REVISION in values or AMANDA_TEST in values:
            raise ValueError("remove Amanda owner and revision when disabling submission")
        return False
    required = {
        "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_U1_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_U2_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_U3_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_BM4_ENABLED": "true",
        "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE": "production-v1",
        "BILLIONMAIL_MAIL_DELIVERY_ENABLED": "false",
        "CONSOLE_HOST": AMANDA_HOST,
        "BILLIONMAIL_OKWHIP_PUBLIC_URL": "https://" + AMANDA_HOST,
        "BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN": "https://" + AMANDA_HOST,
    }
    if (enabled != "true" or any(values.get(k) != v for k, v in required.items()) or
            "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED" in values or values.get(AB_SCOPE)):
        raise ValueError("Amanda submission requires the production AliMail and U2 profile without a test cohort")
    if AMANDA_TEST in values and (not re.fullmatch("[0-9a-f]{64}", values[AMANDA_TEST]) or values[AMANDA_TEST] == "0" * 64):
        raise ValueError("expected private self-test scope digest")
    owner = values.get(AMANDA_OWNER, "")
    if not re.fullmatch("[1-9][0-9]{0,18}", owner) or int(owner) > (1 << 63) - 1:
        raise ValueError("Amanda submission requires a positive owner account ID")
    revision = values.get(AMANDA_REVISION, "")
    if not re.fullmatch("[0-9a-f]{40}", revision) or revision == "0" * 40:
        raise ValueError("Amanda submission requires the reviewed core revision")
    return True


def require_amanda_binary():
    # Reject legacy binaries even if an operator copied their revision into
    # runtime.env. The reviewed image digest remains the trust boundary.
    if CORE_BINARY.is_symlink() or not CORE_BINARY.is_file():
        raise ValueError("regular core binary required")
    with CORE_BINARY.open("rb") as stream, mmap.mmap(stream.fileno(), 0, access=mmap.ACCESS_READ) as image:
        for marker in (AMANDA.encode("ascii"), AMANDA_OWNER.encode("ascii"), b"mail_amanda_dispatch"):
            if image.find(marker) < 0:
                raise ValueError("core lacks Amanda submission support")
        if os.getenv(DIRECTMAIL) == "true" and any(image.find(marker) < 0 for marker in (
                DIRECTMAIL.encode("ascii"), DM_PASSWORD_FILE.encode("ascii"), b"smtpdm.aliyun.com:465")):
            raise ValueError("core lacks DirectMail submission support")
        if AMANDA_TEST in os.environ and image.find(b"mail_amanda_self_test") < 0:
            raise ValueError("core lacks owner self-test support")


def configure_alimail(directory, ai_token, ai_master):
    # Neither runtime.env nor an image may supply credentials or turn on general delivery.
    if any(name in os.environ for name in ("BILLIONMAIL_OKWHIP_OUTREACH_KEY",
                                          "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE",
                                          "BILLIONMAIL_OKWHIP_OUTREACH_ENABLED")):
        raise ValueError("unexpected outreach environment")
    amanda = amanda_mode(os.environ)
    switches = (os.getenv("BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED", "false"),
                os.getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "false"))
    # Only the broker and its egress filters consume these reviewed addresses.
    pins = [os.environ.pop(name, "") for name in ("ALIMAIL_SMTP_IPV4", "ALIMAIL_IMAP_IPV4")]
    os.environ.pop("DIRECTMAIL_SMTP_IPV4", None)
    if switches == ("false", "false") and not any(pins):
        return
    if switches != ("true", "true") or not all(pins):
        raise ValueError("incomplete AliMail opt-in")
    if amanda:
        require_amanda_binary()
    elif len(os.getenv(AB_SCOPE, "").split(",")) != 5:
        raise ValueError("existing private A/B test cohort required")
    if os.getenv(DIRECTMAIL) == "true":
        os.environ[DM_PASSWORD_FILE] = directmail_secret(directory)
    os.environ["BILLIONMAIL_OKWHIP_OUTREACH_KEY"] = outreach_key(directory, ai_token, ai_master)
    os.environ["BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE"] = str(directory / "outreach-broker-token")


def main():
    for key, value in FIXED.items():
        if os.getenv(key) != value:
            raise ValueError("fixed production safety environment changed")
    if os.getenv("ADMIN_PASSWORD") is not None:
        raise ValueError("administrator password must come from the owner file, not the environment")
    u2 = os.getenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
    u2_origin = os.getenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "")
    if u2 not in ("true", "false"):
        raise ValueError("U2 issuance must be explicitly true or false")
    console_host = os.getenv("CONSOLE_HOST")
    if u2_origin and (not console_host or u2_origin != "https://" + console_host or
                      u2_origin != os.getenv("BILLIONMAIL_OKWHIP_PUBLIC_URL")):
        raise ValueError("U2 public origin must be the exact validated HTTPS console origin")
    if u2 == "true" and (not u2_origin or os.getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true"):
        raise ValueError("U2 issuance requires the public HTTPS origin and U1 enabled")
    # MCP exists in production only as the remote read-only SSH socket mode.
    mcp, mode = os.getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "false"), os.getenv("BILLIONMAIL_OKWHIP_MCP_MODE")
    drafts = os.getenv("BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING", "false")
    if drafts not in ("false", "true") or (drafts == "true" and mcp != "true"):
        raise ValueError("draft authoring needs an explicit boolean and enabled MCP")
    audit = os.getenv("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT", "false")
    if audit not in ("false", "true") or (audit == "true" and mcp != "true"):
        raise ValueError("customer audit MCP needs an explicit boolean and enabled MCP")
    acquire = os.getenv("BILLIONMAIL_OKWHIP_MCP_ACQUISITION", "false")
    if acquire not in ("false", "true") or (acquire == "true" and mcp != "true"):
        raise ValueError("acquisition MCP needs an explicit boolean and enabled MCP")
    imports = os.getenv("BILLIONMAIL_OKWHIP_MCP_IMPORT", "false")
    if imports not in ("false", "true") or (imports == "true" and mcp != "true"):
        raise ValueError("import MCP needs an explicit boolean and enabled MCP")
    audit_exec = os.getenv("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC", "false")
    if audit_exec not in ("false", "true") or (audit_exec == "true" and audit != "true"):
        raise ValueError("customer audit MCP execution needs an explicit boolean and the audit contract")
    if not (mcp == "false" and mode is None):
        if mcp != "true" or mode != "remote-readonly" or os.getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true":
            raise ValueError("MCP is allowed only in the remote read-only mode")
        if os.getenv("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT") is not None:
            raise ValueError("production MCP never opens a TCP port")
        socket_dir = Path("/run/okwhip-mcp")
        meta = socket_dir.lstat()
        if socket_dir.is_symlink() or not socket_dir.is_dir() or meta.st_uid != 0 or meta.st_gid == 0 or (meta.st_mode & 0o7777) != 0o2750:
            raise ValueError("MCP socket directory must be root-owned setgid 2750 with the okwhip-mcp group")
    if not os.getenv("BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS") or not os.getenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "").startswith("https://"):
        raise ValueError("exact HTTPS console origin and connector trust required")
    ready = guard("core")
    if os.getenv("BILLIONMAIL_AI_BROKER_URL") != "http://" + ready["broker_ipv4"] + ":8088":
        raise ValueError("guard broker mismatch")
    ai_token = private(Path("/run/secrets/ai-broker-token"), 64, b"[0-9a-f]{64}")
    ai_master = private(Path("/run/secrets/ai-master-key"), 32)
    configure_alimail(Path("/run/secrets"), ai_token, ai_master)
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
    os.execv(str(CORE_BINARY), [str(CORE_BINARY)])


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("Production core startup refused: " + str(error), file=sys.stderr)
        sys.exit(1)
