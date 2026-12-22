"""Validate the one rendered production composition; no overlays accepted.

Okwhip modification, 2026-11-30.
"""
import json
import socket
import ssl
import stat
import threading
from pathlib import Path

import state as profile

HERE = Path(__file__).resolve().parent
LOCAL_AI = HERE.parent / "local-ai"
OUTREACH_KEY = "/run/secrets/outreach-key"
OUTREACH_TOKEN = "/run/secrets/outreach-broker-token"
DIRECTMAIL_PASSWORD = "/run/secrets/directmail-smtp-password"
SERVICES = {"core-guard", "broker-guard", "connector-guard", "core", "broker", "cloudflared", "pgsql", "redis"}
NETWORKS = {"isolated", "broker-egress", "tunnel-egress"}
VOLUMES = {"core-guard-state", "broker-guard-state", "connector-guard-state", "pg-data", "pg-socket",
           "core-conf", "core-data", "core-logs", "core-templates"}
GUARD_ENTRY = ["/usr/bin/python3", "/opt/billionmail/production/guard/guard.py"]
CORE_ENTRY = ["/usr/bin/python3", "/opt/billionmail/production/core_entry.py"]
BROKER_ENTRY = ["/usr/bin/python3", "/opt/billionmail/production/broker_entry.py"]
CLOUDFLARED_ENTRY = ["/usr/local/bin/cloudflared"]
CLOUDFLARED_COMMAND = ["tunnel", "--no-autoupdate", "--protocol", "http2", "--edge-ip-version", "auto",
                       "--metrics", "127.0.0.1:20241", "run", "--token-file", "/run/secrets/tunnel-token"]
HTTP_HEALTH = ["CMD", "/usr/bin/python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:80/favicon.ico', timeout=2).close()"]
BROKER_HEALTH = ["CMD", "/usr/bin/python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8088/health', timeout=2).close()"]
CLOUDFLARED_HEALTH = ["CMD", "/usr/local/bin/cloudflared", "tunnel", "--metrics", "127.0.0.1:20241", "ready"]
PG_COMMAND = ["postgres", "-c", "listen_addresses=", "-c", "unix_socket_directories=/var/run/postgresql"]
REDIS_COMMAND = 'umask 077; printf "requirepass %s\\n" "${REDISPASS}" >/tmp/redis.conf; exec redis-server /tmp/redis.conf --save "" --appendonly no'
IMAGE_KEYS = {"core-guard": "GUARD_IMAGE", "broker-guard": "GUARD_IMAGE", "connector-guard": "GUARD_IMAGE",
              "core": "CORE_IMAGE", "broker": "BROKER_IMAGE", "cloudflared": "CLOUDFLARED_IMAGE",
              "pgsql": "PG_IMAGE", "redis": "REDIS_IMAGE"}
FORBIDDEN = ("privileged", "pid", "ipc", "uts", "userns_mode", "devices", "device_cgroup_rules", "sysctls", "links",
             "external_links", "volumes_from", "configs", "secrets", "container_name", "post_start", "pre_stop",
             "ports", "expose", "build", "dns_search", "dns_opt", "cgroup_parent", "runtime", "group_add")


def fail(message):
    raise ValueError(message)


def bind(source, target):
    return ("bind", str(source), target, True)


def bind_rw(source, target):
    return ("bind", str(source), target, False)


def volume(source, target, ro=False):
    return ("volume", source, target, ro)


def mounts(service):
    return {(m["type"], m["source"], m["target"], bool(m.get("read_only"))) for m in service.get("volumes", [])}


def outreach_paths(values, state_dir):
    # Compose requires static mounts. While disabled reuse a non-secret file
    # already mounted in both services, never a real key or the state directory.
    enabled = bool(profile.alimail_targets(values))
    dm = values.get(profile.DIRECTMAIL) == "true"
    return {"DIRECTMAIL_PASSWORD_PATH": str(state_dir / profile.DM_SECRET if dm else HERE / "attest.py"),
            "OUTREACH_KEY_PATH": str(state_dir / "outreach-key" if enabled else HERE / "attest.py"),
            "OUTREACH_BROKER_TOKEN_PATH": str(state_dir / "outreach-broker-token" if enabled else HERE / "attest.py"),
            "OUTREACH_BROKER_TOKEN_FILE": OUTREACH_TOKEN if enabled else ""}


def compose_env(values, state_dir):
    return {**values, **outreach_paths(values, state_dir), "RUNTIME_ENV": str(state_dir / "runtime.env"),
            "BROKER_TOKEN_PATH": str(state_dir / "ai-broker-token"),
            "MASTER_KEY_PATH": str(state_dir / "ai-master-key"),
            "ORIGIN_TLS_PATH": str(state_dir / "origin-tls"), "SSO_SECRETS_PATH": str(state_dir / "sso"),
            "ADMIN_SECRETS_PATH": str(state_dir / "admin"),
            "TUNNEL_TOKEN_PATH": str(state_dir / "tunnel-token"), "ORIGIN_CA_PATH": str(state_dir / "origin-ca.pem"),
            "EDGE_IPV6": values.get("EDGE_IPV6", ""), "MCP_SOCKET_DIR": profile.MCP_SOCKET_DIR}


def base_command(state_dir):
    return ["docker", "compose", "-p", profile.PROJECT, "-f", str(HERE / "compose.yaml"),
            "--env-file", str(state_dir / "runtime.env")]


def expected_mounts(state_dir, paths):
    return {
        "core-guard": {bind(HERE / "guard", "/opt/billionmail/production/guard"), volume("core-guard-state", "/run/production-guard")},
        "broker-guard": {bind(HERE / "guard", "/opt/billionmail/production/guard"), volume("broker-guard-state", "/run/production-guard")},
        "connector-guard": {bind(HERE / "guard", "/opt/billionmail/production/guard"), volume("connector-guard-state", "/run/production-guard")},
        "core": {bind(HERE / "core_entry.py", "/opt/billionmail/production/core_entry.py"),
                 bind(HERE / "attest.py", "/opt/billionmail/production/attest.py"),
                 bind(state_dir / "runtime.env", "/opt/billionmail/.env"),
                 bind(state_dir / "ai-broker-token", "/run/secrets/ai-broker-token"),
                 bind(state_dir / "ai-master-key", "/run/secrets/ai-master-key"),
                 bind(paths["OUTREACH_KEY_PATH"], OUTREACH_KEY),
                 bind(paths["DIRECTMAIL_PASSWORD_PATH"], DIRECTMAIL_PASSWORD),
                 bind(paths["OUTREACH_BROKER_TOKEN_PATH"], OUTREACH_TOKEN),
                 bind(state_dir / "origin-tls", "/etc/ssl/mail"),
                 bind(state_dir / "sso", "/run/secrets/okwhip-sso"),
                 bind(state_dir / "admin", "/run/secrets/okwhip-admin"),
                 bind_rw(profile.MCP_SOCKET_DIR, "/run/okwhip-mcp"),
                 volume("core-guard-state", "/run/production-guard", True),
                 volume("pg-socket", "/opt/billionmail/postgresql-socket", True),
                 volume("core-conf", "/opt/billionmail/conf"), volume("core-data", "/opt/billionmail/core/data"),
                 volume("core-logs", "/opt/billionmail/core/logs"), volume("core-templates", "/opt/billionmail/core/template")},
        "broker": {bind(HERE / "broker_entry.py", "/opt/billionmail/production/broker_entry.py"),
                   bind(HERE / "attest.py", "/opt/billionmail/production/attest.py"),
                   bind(LOCAL_AI / "broker", "/opt/billionmail/local-ai/broker"),
                   bind(LOCAL_AI / "providers.json", "/opt/billionmail/local-ai/providers.json"),
                   bind(state_dir / "ai-broker-token", "/run/secrets/ai-broker-token"),
                   bind(paths["OUTREACH_BROKER_TOKEN_PATH"], OUTREACH_TOKEN),
                   volume("broker-guard-state", "/run/production-guard", True)},
        "cloudflared": {bind(state_dir / "tunnel-token", "/run/secrets/tunnel-token"),
                        bind(state_dir / "origin-ca.pem", "/etc/cloudflared/origin-ca.pem")},
        "pgsql": {volume("pg-data", "/var/lib/postgresql/data"), volume("pg-socket", "/var/run/postgresql")},
        "redis": set(),
    }


def internal_env(values):
    return {k + "_IPV" + v: values[k + "_IPV" + v] for k in ("CORE", "REDIS", "BROKER", "CONNECTOR") for v in "46"}


def validate(config, values, state_dir, inspect):
    """inspect(image) -> docker image metadata; injected so tests stay offline."""
    if set(config.get("services", {})) != SERVICES or set(config.get("networks", {})) != NETWORKS or set(config.get("volumes", {})) != VOLUMES:
        fail("fixed production services/networks/volumes required")
    if config.get("configs") or config.get("secrets"):
        fail("unexpected configuration sources")
    labels = {profile.OWNER_LABEL: values["OWNER_ID"], profile.PROFILE_LABEL: profile.PROFILE}
    for kind in ("networks", "volumes"):
        for role, item in config[kind].items():
            if item.get("name") != profile.PROJECT + "_" + role or item.get("external") or item.get("driver_opts") or item.get("labels") != labels:
                fail("owned fixed resource definitions required")
            if item.get("driver", "bridge" if kind == "networks" else "local") != ("bridge" if kind == "networks" else "local"):
                fail("custom resource driver refused")
    for name, internal, prefix in (("isolated", True, "INTERNAL"), ("broker-egress", False, "BROKER_EGRESS"), ("tunnel-egress", False, "TUNNEL_EGRESS")):
        network = config["networks"][name]
        if bool(network.get("internal")) != internal or not network.get("enable_ipv6"):
            fail("network isolation changed: " + name)
        wanted = [{"subnet": values[prefix + "_NET" + v], "gateway": values[prefix + "_GATEWAY" + v]} for v in "46"]
        if network.get("ipam", {}).get("config") != wanted:
            fail("static network plan changed: " + name)
    paths = outreach_paths(values, state_dir)
    amanda = profile.amanda_mode(values)
    if paths["OUTREACH_BROKER_TOKEN_FILE"]:
        profile.alimail_files(state_dir)
    if values.get(profile.DIRECTMAIL) == "true":
        profile.owner_path(state_dir / profile.DM_SECRET)
        profile.directmail_secret(state_dir)
    mounts_wanted = expected_mounts(state_dir, paths)
    for name, service in config["services"].items():
        if service.get("labels") != labels or service.get("platform") != "linux/amd64" or service.get("image") != values[IMAGE_KEYS[name]] or service.get("pull_policy") != "never":
            fail("verified immutable images and owner labels required")
        if any(service.get(k) for k in FORBIDDEN):
            fail("publication, privileges, namespaces or hooks refused: " + name)
        if service.get("security_opt") != ["no-new-privileges:true"]:
            fail("fixed no-new-privileges required")
        if name != "pgsql" and (not service.get("read_only") or set(service.get("cap_drop", [])) != {"ALL"}):
            fail("read-only unprivileged service required: " + name)
        caps = {"core": {"NET_BIND_SERVICE"}}.get(name, {"NET_ADMIN"} if name.endswith("-guard") else set())
        if set(service.get("cap_add", [])) != caps:
            fail("unexpected capabilities refused: " + name)
        if name == "pgsql" and set(service.get("cap_drop", [])) != {"NET_ADMIN", "NET_RAW"}:
            fail("PostgreSQL namespace capabilities refused")
        if service.get("extra_hosts") and name != "core-guard":
            fail("custom host mapping refused")
        tmpfs = {"core": ["/tmp:rw,noexec,nosuid,size=64m"], "broker": ["/tmp:rw,noexec,nosuid,size=32m"],
                 "redis": ["/tmp:rw,noexec,nosuid,size=16m", "/data:rw,noexec,nosuid,size=16m"]}.get(name, [])
        if service.get("tmpfs", []) != tmpfs:
            fail("unexpected temporary mount")
        dns = [values["RESOLVER_IPV4"]] if name in ("broker-guard", "connector-guard") else []
        if service.get("dns", []) != dns:
            fail("only the egress guards use the one reviewed resolver")
        if mounts(service) != mounts_wanted[name] or len(service.get("volumes", [])) != len(mounts_wanted[name]):
            fail("unexpected storage or bind mount: " + name)
        for mount in service.get("volumes", []):
            # The only writable bind: the MCP socket directory, never auto-created.
            if mount["type"] == "bind" and not mount.get("read_only") and (
                    mount["source"] != profile.MCP_SOCKET_DIR or mount.get("bind", {}).get("create_host_path") is not False):
                fail("writable bind must be the existing MCP socket directory")
            if mount["type"] == "bind":
                if mount["target"] in (OUTREACH_KEY, OUTREACH_TOKEN, DIRECTMAIL_PASSWORD) and mount.get("bind", {}).get("create_host_path") is not False:
                    fail("AliMail mounts must never auto-create host paths")
                path = Path(mount["source"])
                mode = path.lstat()
                if path.is_symlink() or not (stat.S_ISREG(mode.st_mode) or stat.S_ISDIR(mode.st_mode)):
                    fail("bind source must be a real regular file or directory")
        network_mode, networks = service.get("network_mode"), service.get("networks", {})
        shared = {"core": "service:core-guard", "broker": "service:broker-guard", "cloudflared": "service:connector-guard", "pgsql": "none"}
        if name in shared:
            if network_mode != shared[name] or networks:
                fail(name + " must share only its own guard namespace")
        else:
            attached = {"core-guard": {"isolated"}, "broker-guard": {"isolated", "broker-egress"},
                        "connector-guard": {"isolated", "tunnel-egress"}, "redis": {"isolated"}}[name]
            if network_mode or set(networks) != attached:
                fail("unexpected network attachment: " + name)
            addresses = {"core-guard": {"isolated": "CORE"}, "redis": {"isolated": "REDIS"},
                         "broker-guard": {"isolated": "BROKER", "broker-egress": "BROKER_EGRESS"},
                         "connector-guard": {"isolated": "CONNECTOR", "tunnel-egress": "CONNECTOR_EGRESS"}}[name]
            for network, prefix in addresses.items():
                if networks[network].get("ipv4_address") != values[prefix + "_IPV4"] or networks[network].get("ipv6_address") != values[prefix + "_IPV6"]:
                    fail("fixed service address required: " + name)
        health = service.get("healthcheck", {})
        if health.get("disable") or not health.get("test"):
            fail("healthcheck required")
        if name.endswith("-guard"):
            role = name[:-6]
            if service.get("entrypoint") != GUARD_ENTRY or service.get("command") != [role, "run"] or health["test"] != ["CMD", *GUARD_ENTRY, role, "health"]:
                fail("fixed guard entrypoint, role and health required")
        fixed = {"core": (CORE_ENTRY, [], HTTP_HEALTH), "broker": (BROKER_ENTRY, [], BROKER_HEALTH),
                 "cloudflared": (CLOUDFLARED_ENTRY, CLOUDFLARED_COMMAND, CLOUDFLARED_HEALTH)}
        if name in fixed and (service.get("entrypoint"), service.get("command"), health["test"]) != fixed[name]:
            fail("fixed entrypoint, command and health required: " + name)
        if name == "pgsql" and service.get("command") != PG_COMMAND:
            fail("fixed PostgreSQL command required")
        if name == "redis":
            command = service.get("command")
            if service.get("entrypoint") != ["/bin/sh", "-ec"] or not isinstance(command, list) or len(command) != 1 or command[0].replace("$$", "$") != REDIS_COMMAND:
                fail("fixed Redis command required")
        if name == "cloudflared":
            if service.get("user") != "65532:65532":
                fail("connector must run as the image's non-root user")
        elif service.get("user"):
            fail("unexpected user override")
        metadata = inspect(service["image"])
        if metadata.get("Os") != "linux" or metadata.get("Architecture") != "amd64":
            fail("linux/amd64 image required")
        image_labels = metadata.get("Config", {}).get("Labels") or {}
        if any(item.startswith(("BILLIONMAIL_OKWHIP_OUTREACH_", "BILLIONMAIL_OKWHIP_ALIMAIL_",
                                "BILLIONMAIL_OKWHIP_AMANDA_", "BILLIONMAIL_OKWHIP_DIRECTMAIL_", "DIRECTMAIL_", "ALIMAIL_", "OKWHIP_AB_TEST_RECIPIENTS="))
               for item in metadata.get("Config", {}).get("Env") or []):
            fail("image may not configure mailboxes or outreach")
        if name == "core" and (image_labels.get("org.okwhip.local-ai.profile") != "local-ai-v1" or image_labels.get("org.okwhip.core.trusted-proxy") != "v1" or not image_labels.get("org.opencontainers.image.revision")):
            fail("core image must be the verified functional build with the trusted-proxy fix")
        if name == "core" and amanda and image_labels.get("org.opencontainers.image.revision") != values[profile.AMANDA_REVISION]:
            fail("core image does not match the reviewed Amanda revision")
        if name.endswith("-guard") and image_labels.get("org.okwhip.console-guard.policy") != "console-v1":
            fail("verified guard runtime base required")
        if name == "cloudflared" and str(metadata.get("Config", {}).get("User", "")) not in ("nonroot", "65532", "65532:65532"):
            fail("cloudflared image must default to its non-root user")
    services = config["services"]
    if services["core-guard"].get("extra_hosts") != ["redis=" + values["REDIS_IPV4"]]:
        fail("only the fixed Redis host entry is allowed")
    internal = internal_env(values)
    alimail = {key: values.get(key, default) for key, default in (
        ("BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED", "false"), ("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED", "false"),
        (profile.DIRECTMAIL, "false"), ("DIRECTMAIL_SMTP_IPV4", ""),
        ("ALIMAIL_SMTP_IPV4", ""), ("ALIMAIL_IMAP_IPV4", ""))}
    wanted_env = {
        "core-guard": internal,
        "broker-guard": {**internal, **alimail, "BROKER_EGRESS_IPV4": values["BROKER_EGRESS_IPV4"],
                         "BROKER_EGRESS_IPV6": values["BROKER_EGRESS_IPV6"], "RESOLVER_IPV4": values["RESOLVER_IPV4"]},
        "connector-guard": {**internal, "CONNECTOR_EGRESS_IPV4": values["CONNECTOR_EGRESS_IPV4"], "CONNECTOR_EGRESS_IPV6": values["CONNECTOR_EGRESS_IPV6"],
                            "RESOLVER_IPV4": values["RESOLVER_IPV4"], "EDGE_IPV4": values["EDGE_IPV4"], "EDGE_IPV6": values.get("EDGE_IPV6", "")},
        "broker": {**alimail, "PYTHONDONTWRITEBYTECODE": "1", "BILLIONMAIL_AI_BROKER_TOKEN_FILE": "/run/secrets/ai-broker-token",
                   profile.AMANDA: values.get(profile.AMANDA, "false"),
                   "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE": paths["OUTREACH_BROKER_TOKEN_FILE"],
                   "BILLIONMAIL_AI_BROKER_CORE_IPS": values["CORE_IPV4"] + "," + values["CORE_IPV6"],
                   "BILLIONMAIL_AI_PROVIDER_CATALOG": "/opt/billionmail/local-ai/providers.json"},
        "pgsql": {"POSTGRES_DB": "billionmail", "POSTGRES_USER": "billionmail", "POSTGRES_PASSWORD": values["DBPASS"],
                  "POSTGRES_INITDB_ARGS": "--auth-local=scram-sha-256 --auth-host=reject"},
        "redis": {"REDISPASS": values["REDISPASS"]},
    }
    for name, env in wanted_env.items():
        if services[name].get("environment") != env:
            fail("service environment changed: " + name)
    if services["cloudflared"].get("environment"):
        fail("connector receives no environment; its token is a mounted file")
    if services["core"].get("environment") != values:
        fail("core may receive only the validated private runtime environment")
    depends = {"core": {"core-guard", "pgsql", "redis", "broker"}, "broker": {"broker-guard"}, "cloudflared": {"connector-guard", "core"}}
    for name, wanted in depends.items():
        actual = services[name].get("depends_on", {})
        if set(actual) != wanted or any(x.get("condition") != "service_healthy" for x in actual.values()):
            fail(name + " must wait for its dependencies to be healthy")


def origin_handshake(state_dir, host):
    """Offline proof that the origin pair matches, chains to the CA cloudflared
    trusts, and is valid for the exact console host (originServerName)."""
    server = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    server.minimum_version = ssl.TLSVersion.TLSv1_2
    server.load_cert_chain(str(state_dir / "origin-tls" / "cert.pem"), str(state_dir / "origin-tls" / "key.pem"))
    client = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    client.load_verify_locations(cafile=str(state_dir / "origin-ca.pem"))
    left, right = socket.socketpair()
    errors = []

    def serve():
        try:
            with server.wrap_socket(right, server_side=True) as tls:
                tls.recv(1)
        except (OSError, ssl.SSLError) as error:
            errors.append(error)

    worker = threading.Thread(target=serve, daemon=True)
    worker.start()
    try:
        with client.wrap_socket(left, server_hostname=host) as tls:
            tls.sendall(b"x")
    except ssl.SSLError:
        fail("origin certificate does not verify against the origin CA for the console host")
    finally:
        worker.join(5)
    if errors:
        fail("origin certificate pair refused")


def mcp_socket_dir(directory=None):
    """Host directory for the remote MCP socket: root-owned, setgid 2750,
    group okwhip-mcp, a real directory (tmpfiles recreates it at boot)."""
    import grp
    path = Path(directory or profile.MCP_SOCKET_DIR)
    try:
        meta = path.lstat()
        group = grp.getgrnam(profile.MCP_GROUP).gr_gid
    except (OSError, KeyError):
        fail("MCP socket directory or okwhip-mcp group missing; install the reviewed tmpfiles entry first")
    if not stat.S_ISDIR(meta.st_mode) or meta.st_uid != 0 or meta.st_gid != group or group == 0 or stat.S_IMODE(meta.st_mode) != 0o2750:
        fail("MCP socket directory must be a real root:okwhip-mcp 2750 directory")


def sso_files(values, state_dir):
    secret = state_dir / "sso" / "google-client-secret"
    if values.get("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID") and not secret.is_file():
        fail("Google sign-in configured without its owner-placed secret file")
