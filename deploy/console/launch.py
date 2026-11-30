#!/usr/bin/env python3
"""Validate exactly this console composition; never accept overlays or print secrets."""
import ipaddress
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys

HERE = Path(__file__).resolve().parent
PROJECT = "okwhip-console"
REQUIRED = {"CORE_IMAGE", "GUARD_IMAGE", "PG_IMAGE", "REDIS_IMAGE", "DBNAME", "DBUSER", "DBPASS",
            "REDISPASS", "ADMIN_USERNAME", "ADMIN_PASSWORD", "SafePath", "BILLIONMAIL_HOSTNAME", "HTTP_PORT",
            "HTTPS_PORT", "TZ", "FAIL2BAN_INIT", "IP_WHITELIST_ENABLE", "BILLIONMAIL_MAIL_DELIVERY_ENABLED", "CONSOLE_NET4",
            "CONSOLE_GATEWAY4", "CONSOLE_IPV4", "REDIS_IPV4", "CONSOLE_NET6", "CONSOLE_GATEWAY6",
            "CONSOLE_IPV6", "REDIS_IPV6"}


def execute(args, env=None, timeout=60):
    result = subprocess.run(args, capture_output=True, text=True, env=env, timeout=timeout)
    if result.returncode:
        raise RuntimeError("command failed without exposing configuration: " + args[0])
    return result.stdout


def private_env(path):
    metadata = path.lstat()
    if not stat.S_ISREG(metadata.st_mode) or metadata.st_uid != os.getuid() or metadata.st_mode & 0o077:
        raise ValueError("runtime env must be an owner-only regular file")
    values = {}
    for raw in path.read_text().splitlines():
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        key, separator, value = raw.partition("=")
        if not separator or key.strip() != key or key in values or not re.fullmatch(r"[A-Za-z][A-Za-z0-9_]*", key):
            raise ValueError("invalid runtime env structure")
        if any(character in value for character in "$\\\"'\r\n") or value.strip() != value:
            raise ValueError("interpolation/quoting is not allowed")
        if key not in REQUIRED and not re.fullmatch(r"BILLIONMAIL_OKWHIP_[A-Z0-9_]+", key):
            raise ValueError("unsupported runtime env key")
        if any(marker in value.upper() for marker in ("REPLACE_", "TODO", "PLACEHOLDER", "CHANGE_ME")):
            raise ValueError("placeholder configuration refused")
        values[key] = value
    if not REQUIRED.issubset(values):
        raise ValueError("required runtime env keys missing")
    for key in ("DBPASS", "REDISPASS", "ADMIN_PASSWORD"):
        if not re.fullmatch(r"[A-Za-z0-9_-]{24,128}", values[key]):
            raise ValueError("secret must be generated base64url/hex, 24-128 characters")
    if len({values[key] for key in ("DBPASS", "REDISPASS", "ADMIN_PASSWORD")}) != 3:
        raise ValueError("distinct secrets required")
    if values["DBNAME"] != "billionmail" or values["DBUSER"] != "billionmail":
        raise ValueError("console requires original database/user")
    if values["BILLIONMAIL_MAIL_DELIVERY_ENABLED"] != "false" or values["FAIL2BAN_INIT"] != "n" or values["HTTP_PORT"] != "80" or values["HTTPS_PORT"] != "443":
        raise ValueError("unsafe console mode or ports")
    if values["IP_WHITELIST_ENABLE"] != "false":
        raise ValueError("explicit original default whitelist=false required")
    if not re.fullmatch(r"[A-Za-z0-9_-]{12,64}", values["SafePath"]):
        raise ValueError("private path must be generated")
    if not re.fullmatch(r"[A-Za-z0-9_-]{3,64}", values["ADMIN_USERNAME"]):
        raise ValueError("invalid admin name")
    for key in ("CORE_IMAGE", "GUARD_IMAGE", "PG_IMAGE", "REDIS_IMAGE"):
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._/:\-]*@sha256:[0-9a-f]{64}", values[key]):
            raise ValueError("verified immutable local image required")
    networks = [ipaddress.ip_network(values["CONSOLE_NET" + str(version)], strict=True) for version in (4, 6)]
    if networks[0].version != 4 or networks[1].version != 6 or networks[0].prefixlen != 24 or networks[1].prefixlen != 64 or not any(networks[0].subnet_of(ipaddress.ip_network(prefix)) for prefix in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")) or not networks[1].subnet_of(ipaddress.ip_network("fc00::/7")):
        raise ValueError("private dual-stack networks required")
    for network in networks:
        version = str(network.version)
        addresses = [ipaddress.ip_address(values[key + version]) for key in ("CONSOLE_GATEWAY", "CONSOLE_IPV", "REDIS_IPV")]
        if len(set(addresses)) != 3 or any(address not in network or address == network.network_address or address == network.broadcast_address for address in addresses):
            raise ValueError("invalid or overlapping static addresses")
    return values, networks


def local_engine(values, path):
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "HOME": str(Path.home()), **values, "RUNTIME_ENV": str(path)}
    if "DOCKER_CONFIG" in os.environ:
        env["DOCKER_CONFIG"] = os.environ["DOCKER_CONFIG"]
    host, selected = os.environ.get("DOCKER_HOST", ""), os.environ.get("DOCKER_CONTEXT", "")
    if host and selected:
        raise ValueError("ambiguous Docker host/context refused")
    if host:
        endpoint = host
    else:
        command = ["docker", "context", "inspect"] + ([selected] if selected else [])
        context = json.loads(execute(command, env))[0]
        endpoint = context["Endpoints"]["docker"]["Host"]
    if not endpoint.startswith("unix://"):
        raise ValueError("only the local Docker engine is permitted")
    # Freeze one endpoint for every later CLI call; never inherit context precedence.
    env["DOCKER_HOST"] = endpoint
    return env


def rendered(values, path):
    env = local_engine(values, path)
    base = ["docker", "compose", "-p", PROJECT, "-f", str(HERE / "compose.yaml"), "--env-file", str(path)]
    config = json.loads(execute(base + ["config", "--format", "json"], env))
    if set(config["services"]) != {"core", "guard", "pgsql", "redis"} or set(config["networks"]) != {"isolated"}:
        raise ValueError("unexpected service/network")
    network = config["networks"]["isolated"]
    if network.get("driver") != "bridge" or not network.get("internal") or not network.get("enable_ipv6"):
        raise ValueError("network isolation missing")
    for volume in config.get("volumes", {}).values():
        if volume.get("external") or volume.get("driver_opts") or volume.get("driver", "local") != "local" or not volume.get("name", "").startswith(PROJECT + "_"):
            raise ValueError("external/custom volume refused")
    for name, service in config["services"].items():
        if service.get("ports") or service.get("privileged") or service.get("pid") or service.get("devices") or service.get("extra_hosts") and name != "guard":
            raise ValueError("unexpected exposure/namespace")
        if service.get("platform") != "linux/amd64":
            raise ValueError("explicit linux/amd64 platform required")
        if name == "guard" and service.get("extra_hosts") != ["redis=" + values["REDIS_IPV4"]]:
            raise ValueError("only exact Redis hosts mapping permitted")
        if service.get("pull_policy") != "never":
            raise ValueError("implicit pull refused")
        if name == "core":
            if service.get("network_mode") != "service:guard" or service.get("networks"):
                raise ValueError("core must share only guard namespace")
            if set(service.get("cap_drop", [])) != {"ALL"} or set(service.get("cap_add", [])) != {"NET_BIND_SERVICE"} or not service.get("read_only"):
                raise ValueError("core privilege isolation missing")
            if service.get("environment", {}).get("BILLIONMAIL_MAIL_DELIVERY_ENABLED") != "false":
                raise ValueError("delivery must remain blocked")
            if service.get("entrypoint") != ["/usr/bin/python3", "/opt/billionmail/console-entrypoint.py"] or service.get("command"):
                raise ValueError("core readiness wrapper missing")
            health = service.get("healthcheck", {})
            if health.get("disable") or health.get("test") != ["CMD", "/usr/bin/python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:80/favicon.ico', timeout=2).close()"]:
                raise ValueError("core local HTTP readiness check required")
            for target in ("/run/console-guard", "/opt/billionmail/postgresql-socket"):
                if not any(mount["target"] == target and mount.get("read_only") for mount in service.get("volumes", [])):
                    raise ValueError("core guard/socket volumes must be read-only")
        elif name == "pgsql":
            if service.get("network_mode") != "none" or service.get("networks"):
                raise ValueError("PostgreSQL must have no IP network")
        elif set(service.get("networks", {})) != {"isolated"}:
            raise ValueError("extra network refused")
        if name == "guard" and (set(service.get("cap_drop", [])) != {"ALL"} or set(service.get("cap_add", [])) != {"NET_ADMIN"} or not service.get("read_only")):
            raise ValueError("guard privilege isolation missing")
        if "no-new-privileges:true" not in service.get("security_opt", []):
            raise ValueError("no-new-privileges required")
        for mount in service.get("volumes", []):
            if mount["type"] == "bind":
                allowed = {str(path): "/opt/billionmail/.env", str(HERE / "entrypoint.py"): "/opt/billionmail/console-entrypoint.py"} if name == "core" else {}
                if allowed.get(mount["source"]) != mount["target"] or not mount.get("read_only"):
                    raise ValueError("unexpected bind mount")
            if "docker.sock" in mount.get("source", "") or "postfix" in mount.get("source", ""):
                raise ValueError("Docker socket/mail spool refused")
        image = json.loads(execute(["docker", "image", "inspect", "--platform", "linux/amd64", service["image"]], env))[0]
        if image["Architecture"] != "amd64" or image["Os"] != "linux":
            raise ValueError("only verified linux/amd64 images permitted")
        if name == "guard" and image.get("Config", {}).get("Labels", {}).get("org.okwhip.console-guard.policy") != "console-v1":
            raise ValueError("verified console guard image required")
    return base, env, config


def check_conflicts(networks, env):
    identifiers = execute(["docker", "network", "ls", "-q"], env).split()
    if not identifiers:
        return
    for existing in json.loads(execute(["docker", "network", "inspect", *identifiers], env)):
        for item in existing.get("IPAM", {}).get("Config") or []:
            if "Subnet" not in item:
                continue
            allocated = ipaddress.ip_network(item["Subnet"])
            if any(network.version == allocated.version and network.overlaps(allocated) for network in networks):
                if existing.get("Labels", {}).get("com.docker.compose.project") != PROJECT:
                    raise ValueError("requested subnet overlaps another Docker network")


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in {"validate", "up"}:
        raise ValueError("usage: launch.py validate|up /absolute/private/runtime.env")
    path = Path(sys.argv[2])
    if not path.is_absolute():
        raise ValueError("absolute private env path required")
    values, networks = private_env(path)
    base, env, config = rendered(values, path)
    check_conflicts(networks, env)
    print("console configuration validated; no public ports, mail services or core Docker privileges")
    if sys.argv[1] == "up":
        execute(base + ["up", "-d", "--wait", "--wait-timeout", "90"], env, timeout=110)
        print("console started; this is not production SMTP/firewall acceptance")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("console launch refused: " + str(error), file=sys.stderr)
        sys.exit(1)
