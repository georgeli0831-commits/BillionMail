"""Owner-only production state: validated runtime.env plus private files.

The launcher generates only internal random material (database/Redis/admin
passwords, broker token, master key). Cloudflare, Google and certificate
material is placed by the owner and is never generated, printed or logged.
Okwhip modification, 2026-11-30.
"""
import hashlib
import ipaddress
import json
import os
import re
import stat
import sys
from pathlib import Path

from core_entry import AMANDA, AMANDA_OWNER, AMANDA_REVISION, AMANDA_TEST, DIRECTMAIL, DM_SECRET, amanda_mode, directmail_secret, outreach_key

sys.path.insert(0, str(Path(__file__).resolve().parent / "guard"))
from rules import alimail_targets  # noqa: E402

PROJECT = "okwhip-production"
PROFILE = "production-v1"
OWNER_LABEL = "org.okwhip.production.owner"
PROFILE_LABEL = "org.okwhip.production.profile"
CLOUDFLARED_UID = 65532
IMAGE = re.compile(r"[A-Za-z0-9][A-Za-z0-9._/:\-]*@sha256:[0-9a-f]{64}")
HOST = re.compile(r"(?=.{4,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}")

NETWORKS = {
    "INTERNAL": ("172.29.252.0/24", "fd2a:7c19:37::/64"),
    "BROKER_EGRESS": ("172.29.251.0/24", "fd2a:7c19:38::/64"),
    "TUNNEL_EGRESS": ("172.29.250.0/24", "fd2a:7c19:39::/64"),
}
HOSTS = {"REDIS": ("INTERNAL", 11), "CORE": ("INTERNAL", 12), "BROKER": ("INTERNAL", 13),
         "CONNECTOR": ("INTERNAL", 14), "BROKER_EGRESS": ("BROKER_EGRESS", 13),
         "CONNECTOR_EGRESS": ("TUNNEL_EGRESS", 14)}

FIXED = {
    "DBNAME": "billionmail", "DBUSER": "billionmail", "HTTP_PORT": "80", "HTTPS_PORT": "443",
    "FAIL2BAN_INIT": "n", "IP_WHITELIST_ENABLE": "false",
    "BILLIONMAIL_MAIL_DELIVERY_ENABLED": "false", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED": "true",
    # Ceiling for the owner's HTTPS provider. General SMTP stays hard off.
    "BILLIONMAIL_MAIL_HTTPS_PERMITTED": "true",
    # Selects the exact HTTPS host/origin policy in core instead of loopback-only.
    "BILLIONMAIL_OKWHIP_DEPLOY_PROFILE": "production-v1",
    # BM4 initialization never rewrites an existing administrator; the legacy
    # path would overwrite an imported account's password on every start.
    "BILLIONMAIL_OKWHIP_BM4_ENABLED": "true",
    # The owner's administrator password is a file, never an env value.
    "BILLIONMAIL_OKWHIP_ADMIN_PASSWORD_FILE": "/run/secrets/okwhip-admin/initial-password",
    "BILLIONMAIL_AI_BROKER_TOKEN_FILE": "/run/secrets/ai-broker-token",
    "BILLIONMAIL_AI_MASTER_KEY_FILE": "/run/secrets/ai-master-key",
}
SSO_SECRET_FILE = "/run/secrets/okwhip-sso/google-client-secret"
U2_ISSUANCE = "BILLIONMAIL_OKWHIP_U2_ENABLED"
U2_ORIGIN = "BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN"
OPTIONAL = {"BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE",
            "BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", "BILLIONMAIL_OKWHIP_ACCESS_AUD", "EDGE_IPV6",
            "BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_MCP_MODE", "BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING",
            "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT", "BILLIONMAIL_OKWHIP_MCP_ACQUISITION", "BILLIONMAIL_OKWHIP_MCP_IMPORT",
            "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC", "OKWHIP_AB_TEST_RECIPIENTS", U2_ORIGIN,
            "ALIMAIL_SMTP_IPV4", "ALIMAIL_IMAP_IPV4", "DIRECTMAIL_SMTP_IPV4", AMANDA_OWNER, AMANDA_REVISION, AMANDA_TEST}
# Remote read-only MCP (2026-12-01): only over the SSH forced-command relay to
# a Unix socket in this host directory, created at boot by tmpfiles.
MCP_SOCKET_DIR = "/run/okwhip-mcp"
MCP_GROUP = "okwhip-mcp"
MCP_MODE = "remote-readonly"
GENERATED = {"DBPASS", "REDISPASS", "SafePath", "OWNER_ID"}
REQUIRED = (set(FIXED) | GENERATED | {
    "CORE_IMAGE", "BROKER_IMAGE", "GUARD_IMAGE", "PG_IMAGE", "REDIS_IMAGE", "CLOUDFLARED_IMAGE",
    "ADMIN_USERNAME", "BILLIONMAIL_HOSTNAME", "TZ", "CONSOLE_HOST", "BILLIONMAIL_OKWHIP_PUBLIC_URL",
    "BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS", "BILLIONMAIL_AI_BROKER_URL", "RESOLVER_IPV4", "EDGE_IPV4",
} | {k + "_NET" + v for k in NETWORKS for v in "46"} | {k + "_GATEWAY" + v for k in NETWORKS for v in "46"}
            | {k + "_IPV" + v for k in HOSTS for v in "46"})
# Feature switches the owner may turn on; anything else BILLIONMAIL_OKWHIP_* is refused.
FEATURES = {"BILLIONMAIL_OKWHIP_U1_ENABLED", U2_ISSUANCE, "BILLIONMAIL_OKWHIP_U3_ENABLED", AMANDA, DIRECTMAIL,
            "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED", "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED",
            "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "BILLIONMAIL_OKWHIP_U5_ENABLED",
            "BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_W2_ENABLED"}

# Owner-placed files inside the state directory.
FILES = {
    "ai-broker-token": ("generated", 0o600),
    "ai-master-key": ("generated", 0o600),
    "tunnel-token": ("owner", 0o400),
    "origin-ca.pem": ("owner", 0o444),
}
DIRECTORIES = {"origin-tls": 0o700, "sso": 0o700, "admin": 0o700}


def default_addresses():
    values = {}
    for key, (net4, net6) in NETWORKS.items():
        for version, raw in (("4", net4), ("6", net6)):
            network = ipaddress.ip_network(raw)
            values[key + "_NET" + version] = raw
            values[key + "_GATEWAY" + version] = str(network.network_address + 1)
    for key, (net, host) in HOSTS.items():
        for version, raw in zip("46", NETWORKS[net]):
            # IPv6 suffixes read like the IPv4 ones (.14 -> ::14), as in the local profile.
            offset = host if version == "4" else int(str(host), 16)
            values[key + "_IPV" + version] = str(ipaddress.ip_network(raw).network_address + offset)
    return values


def owner_path(path, directory=False, mode=None, uid=None):
    meta = path.lstat()
    wanted = mode if mode is not None else (0o700 if directory else 0o600)
    owner = os.getuid() if uid is None else uid
    if meta.st_uid != owner or stat.S_IMODE(meta.st_mode) != wanted or not (
            stat.S_ISDIR(meta.st_mode) if directory else stat.S_ISREG(meta.st_mode)):
        raise ValueError("state ownership or private mode invalid: " + path.name)
    return path


def write_new(path, data, mode=0o600):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, mode)
    with os.fdopen(fd, "wb") as stream:
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())


def init(path, core_image, console_host):
    """Create a fresh state directory. Owner-placed files are listed, never created."""
    if not path.is_absolute() or path.parent.resolve() != path.parent or path.exists() or path.is_symlink():
        raise ValueError("fresh canonical absolute state path required")
    if not IMAGE.fullmatch(core_image) or not HOST.fullmatch(console_host):
        raise ValueError("immutable core image and exact lowercase console host required")
    path.mkdir(mode=0o700)
    for name, mode in DIRECTORIES.items():
        (path / name).mkdir(mode=mode)
    values = {**FIXED, "BILLIONMAIL_OKWHIP_MCP_ENABLED": "false", U2_ISSUANCE: "false", **default_addresses(),
              "CORE_IMAGE": core_image, "CONSOLE_HOST": console_host,
              "BILLIONMAIL_HOSTNAME": console_host, "BILLIONMAIL_OKWHIP_PUBLIC_URL": "https://" + console_host,
              "ADMIN_USERNAME": "owner", "TZ": "Asia/Singapore",
              "OWNER_ID": os.urandom(16).hex(), "SafePath": os.urandom(12).hex()}
    values["BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS"] = values["CONNECTOR_IPV4"] + "," + values["CONNECTOR_IPV6"]
    values["BILLIONMAIL_AI_BROKER_URL"] = "http://" + values["BROKER_IPV4"] + ":8088"
    for key in ("DBPASS", "REDISPASS"):
        values[key] = os.urandom(24).hex()
    token, master = os.urandom(32).hex().encode(), os.urandom(32)
    write_new(path / "ai-broker-token", token)
    write_new(path / "ai-master-key", master)
    # Images, resolver and edge targets stay placeholders until the owner reviews them.
    lines = [k + "=" + v for k, v in values.items()] + [
        "BROKER_IMAGE=REPLACE_WITH_REVIEWED_DIGEST", "GUARD_IMAGE=REPLACE_WITH_REVIEWED_DIGEST",
        "PG_IMAGE=REPLACE_WITH_REVIEWED_DIGEST", "REDIS_IMAGE=REPLACE_WITH_REVIEWED_DIGEST",
        "CLOUDFLARED_IMAGE=REPLACE_WITH_REVIEWED_DIGEST", "RESOLVER_IPV4=REPLACE_WITH_REVIEWED_RESOLVER",
        "EDGE_IPV4=REPLACE_WITH_REVIEWED_CLOUDFLARE_EDGE_LIST"]
    write_new(path / "runtime.env", ("\n".join(lines) + "\n").encode())
    state = {"profile": PROFILE, "owner_id": values["OWNER_ID"],
             "token_sha256": hashlib.sha256(token).hexdigest(), "master_sha256": hashlib.sha256(master).hexdigest()}
    write_new(path / "state.json", (json.dumps(state, sort_keys=True) + "\n").encode())
    return values


def _networks(values):
    expected = default_addresses()
    for key, value in expected.items():
        if values[key] != value:
            raise ValueError("fixed production address plan changed: " + key)
    subnets = [ipaddress.ip_network(values[k + "_NET" + v]) for k in NETWORKS for v in "46"]
    return subnets


def load(path, check_owner_files=True):
    if not path.is_absolute() or path.resolve() != path:
        raise ValueError("canonical absolute state path required")
    owner_path(path, True)
    state = json.loads(owner_path(path / "state.json").read_text())
    values = {}
    for raw in owner_path(path / "runtime.env").read_text().splitlines():
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        key, sep, value = raw.partition("=")
        if not sep or key in values or not re.fullmatch("[A-Za-z][A-Za-z0-9_]*", key):
            raise ValueError("unsupported runtime configuration structure")
        if key not in REQUIRED | OPTIONAL | FEATURES:
            raise ValueError("unsupported runtime key: " + key)
        if value.strip() != value or any(c in value for c in "$\\\"'\r\n") or any(
                p in value.upper() for p in ("REPLACE_", "PLACEHOLDER", "CHANGE_ME")):
            raise ValueError("unsafe or placeholder runtime value: " + key)
        values[key] = value
    missing = REQUIRED - set(values)
    if missing:
        raise ValueError("required runtime configuration missing: " + ",".join(sorted(missing)))
    for key in FEATURES & set(values):
        if values[key] not in ("true", "false"):
            raise ValueError("feature switches must be true or false")
    if not re.fullmatch("[0-9a-f]{32}", values["OWNER_ID"]) or state.get("owner_id") != values["OWNER_ID"] or state.get("profile") != PROFILE:
        raise ValueError("state owner/profile mismatch")
    for key, wanted in FIXED.items():
        if values[key] != wanted:
            raise ValueError("fixed production safety configuration changed: " + key)
    # Only the generated internal service passwords have this format; the
    # administrator password is the owner's own and lives in admin/initial-password.
    for key in ("DBPASS", "REDISPASS"):
        if not re.fullmatch("[A-Za-z0-9_-]{24,128}", values[key]):
            raise ValueError("generated 24-128 character private service passwords required")
    if values["DBPASS"] == values["REDISPASS"]:
        raise ValueError("distinct private service passwords required")
    for key in ("CORE_IMAGE", "BROKER_IMAGE", "GUARD_IMAGE", "PG_IMAGE", "REDIS_IMAGE", "CLOUDFLARED_IMAGE"):
        if not IMAGE.fullmatch(values[key]):
            raise ValueError("immutable image digests required")
    if not re.fullmatch("[A-Za-z0-9_-]{12,64}", values["SafePath"]) or not re.fullmatch(r"[^\s=#]{1,64}", values["ADMIN_USERNAME"]):
        raise ValueError("invalid account or safe path")
    host = values["CONSOLE_HOST"]
    if not HOST.fullmatch(host) or values["BILLIONMAIL_OKWHIP_PUBLIC_URL"] != "https://" + host:
        raise ValueError("public URL must be exactly https://<console host>")
    u2_origin = values.get(U2_ORIGIN, "")
    if u2_origin and u2_origin != values["BILLIONMAIL_OKWHIP_PUBLIC_URL"]:
        raise ValueError("U2 public origin must be the exact validated HTTPS console origin")
    if values.get(U2_ISSUANCE) == "true" and (
            not u2_origin or values.get("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true"):
        raise ValueError("U2 issuance requires the public HTTPS origin and U1 enabled")
    subnets = _networks(values)
    if values["BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS"] != values["CONNECTOR_IPV4"] + "," + values["CONNECTOR_IPV6"]:
        raise ValueError("only the connector may be a trusted proxy")
    if values["BILLIONMAIL_AI_BROKER_URL"] != "http://" + values["BROKER_IPV4"] + ":8088":
        raise ValueError("exact internal broker endpoint required")
    _sso(values)
    _mcp(values)
    enabled = bool(alimail_targets(values))
    if not amanda_mode(values) and (enabled or "OKWHIP_AB_TEST_RECIPIENTS" in values):
        # Preserve the existing private test lock. The mailer still enforces
        # its own exact cohort before dispatch, including for legacy states.
        cohort = values.get("OKWHIP_AB_TEST_RECIPIENTS", "").lower().split(",")
        allowed_counts = (5,) if enabled else (5, 10)
        if (len(cohort) not in allowed_counts or len(set(cohort)) != len(cohort)
                or not all(re.fullmatch(r"[^@,\s]+@[^@,\s]+", item) for item in cohort)):
            raise ValueError("existing private A/B test cohort required")
    if check_owner_files:
        files(path, state)
        if enabled:
            alimail_files(path)
        if values.get(DIRECTMAIL) == "true":
            owner_path(path / DM_SECRET)
            directmail_secret(path)
    return values, subnets


def alimail_files(path):
    for name in ("outreach-key", "outreach-broker-token"):
        owner_path(path / name)
    outreach_key(path, owner_path(path / "ai-broker-token").read_bytes(), owner_path(path / "ai-master-key").read_bytes())


def _sso(values):
    """Each sign-in is optional; when configured it must be complete."""
    google = [values.get("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID"), values.get("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE")]
    if any(google) and not all(google):
        raise ValueError("Google sign-in needs both client ID and secret file")
    if google[1] and google[1] != SSO_SECRET_FILE:
        raise ValueError("Google secret must be the fixed mounted file")
    if google[0] and not re.fullmatch(r"[0-9]{6,30}-[a-z0-9]{10,64}\.apps\.googleusercontent\.com", google[0]):
        raise ValueError("invalid Google client ID")
    access = [values.get("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN"), values.get("BILLIONMAIL_OKWHIP_ACCESS_AUD")]
    if any(access) and not all(access):
        raise ValueError("Access sign-in needs both team domain and AUD")
    if access[0] and not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com", access[0]):
        raise ValueError("invalid Access team domain")
    if access[1] and not re.fullmatch("[a-f0-9]{64}", access[1]):
        raise ValueError("invalid Access AUD")


def _mcp(values):
    """MCP is off unless the remote read-only mode is complete; no other mode exists in production."""
    enabled, mode = values.get("BILLIONMAIL_OKWHIP_MCP_ENABLED", "false"), values.get("BILLIONMAIL_OKWHIP_MCP_MODE")
    drafts = values.get("BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING", "false")
    if drafts not in ("false", "true") or (drafts == "true" and enabled != "true"):
        raise ValueError("MCP draft authoring must be explicitly true/false and needs MCP")
    audit = values.get("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT", "false")
    if audit not in ("false", "true") or (audit == "true" and enabled != "true"):
        raise ValueError("MCP customer audit must be explicitly true/false and needs MCP")
    acquire = values.get("BILLIONMAIL_OKWHIP_MCP_ACQUISITION", "false")
    if acquire not in ("false", "true") or (acquire == "true" and enabled != "true"):
        raise ValueError("MCP acquisition must be explicitly true/false and needs MCP")
    imports = values.get("BILLIONMAIL_OKWHIP_MCP_IMPORT", "false")
    if imports not in ("false", "true") or (imports == "true" and enabled != "true"):
        raise ValueError("MCP import must be explicitly true/false and needs MCP")
    audit_exec = values.get("BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC", "false")
    if audit_exec not in ("false", "true") or (audit_exec == "true" and audit != "true"):
        raise ValueError("MCP customer audit execution must be explicitly true/false and needs the audit contract")
    if enabled == "false" and mode is None:
        return
    if enabled != "true" or mode != MCP_MODE or values.get("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true":
        raise ValueError("MCP needs BILLIONMAIL_OKWHIP_MCP_ENABLED=true, BILLIONMAIL_OKWHIP_MCP_MODE=remote-readonly and U1")


def files(path, state):
    for name, digest_key, size, pattern in (("ai-broker-token", "token_sha256", 64, b"[0-9a-f]{64}"),
                                             ("ai-master-key", "master_sha256", 32, None)):
        data = owner_path(path / name).read_bytes()
        if len(data) != size or pattern and not re.fullmatch(pattern, data) or hashlib.sha256(data).hexdigest() != state.get(digest_key):
            raise ValueError("private file length or identity changed: " + name)
    # The connector runs as the image's non-root user and must be able to read only its token.
    owner_path(path / "tunnel-token", mode=0o400, uid=CLOUDFLARED_UID)
    owner_path(path / "origin-ca.pem", mode=0o444)
    owner_path(path / "origin-tls", True)
    owner_path(path / "origin-tls" / "cert.pem", mode=0o444)
    owner_path(path / "origin-tls" / "key.pem")
    owner_path(path / "sso", True)
    secret = path / "sso" / "google-client-secret"
    if secret.exists() or secret.is_symlink():
        owner_path(secret)
    owner_path(path / "admin", True)
    admin = path / "admin" / "initial-password"
    # Checked by mode and size only; the launcher never reads the owner's password.
    if admin.exists() or admin.is_symlink():
        owner_path(admin)
        if not 1 <= admin.lstat().st_size <= 4096:
            raise ValueError("administrator password file size invalid")
