#!/usr/bin/env python3
"""Production profile launcher: init, validate, up, stop, status. Never deletes data.

Usage:
  launch.py init /absolute/state immutable-core-ref console.host.example
  launch.py validate|up|stop|status /absolute/state
Okwhip modification, 2026-11-30.
"""
import ipaddress
import json
import os
import subprocess
import sys
from pathlib import Path

import state as profile
from validate import base_command, compose_env, mcp_socket_dir, origin_handshake, sso_files, validate


def execute(args, env, timeout=60):
    result = subprocess.run(args, env=env, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError("operation failed without exposing configuration: " + " ".join(args[:3]))
    return result.stdout


def engine(values, state_dir):
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "HOME": str(Path.home()), **compose_env(values, state_dir)}
    host, context = os.environ.get("DOCKER_HOST", ""), os.environ.get("DOCKER_CONTEXT", "")
    if host and context:
        raise ValueError("ambiguous Docker host/context refused")
    endpoint = host or json.loads(execute(["docker", "context", "inspect"] + ([context] if context else []), env))[0]["Endpoints"]["docker"]["Host"]
    if not endpoint.startswith("unix:///"):
        raise ValueError("only one local Unix Docker endpoint permitted")
    env["DOCKER_HOST"] = endpoint
    return env


def owned(item, owner, kind, role):
    labels = (item.get("Config", {}).get("Labels") if kind == "container" else item.get("Labels")) or {}
    if labels.get(profile.OWNER_LABEL) != owner or labels.get(profile.PROFILE_LABEL) != profile.PROFILE or labels.get("com.docker.compose.project") != profile.PROJECT:
        raise ValueError("foreign or unlabelled resource with a production name refused")
    if labels.get("com.docker.compose." + ("service" if kind == "container" else kind)) != role:
        raise ValueError("production resource role mismatch")


def preflight(config, values, subnets, env):
    owner = values["OWNER_ID"]
    for kind, items in (("volume", config["volumes"]), ("network", config["networks"])):
        names = execute(["docker", kind, "ls", "--format", "{{.Name}}"], env).splitlines()
        for role, settings in items.items():
            if settings["name"] in names:
                owned(json.loads(execute(["docker", kind, "inspect", settings["name"]], env))[0], owner, kind, role)
    for role in config["services"]:
        ids = execute(["docker", "ps", "-aq", "--no-trunc", "--filter", "name=^/" + profile.PROJECT + "-" + role + "-1$"], env).split()
        if len(ids) > 1:
            raise ValueError("ambiguous service name refused")
        for identifier in ids:
            data = json.loads(execute(["docker", "inspect", identifier], env))[0]
            owned(data, owner, "container", role)
            if data.get("HostConfig", {}).get("PortBindings"):
                raise ValueError("existing production container publishes a host port")
    ids = execute(["docker", "network", "ls", "-q"], env).split()
    for network in json.loads(execute(["docker", "network", "inspect", *ids], env)) if ids else []:
        labels = network.get("Labels") or {}
        ours = labels.get(profile.OWNER_LABEL) == owner and labels.get("com.docker.compose.project") == profile.PROJECT
        for ipam in (network.get("IPAM") or {}).get("Config") or []:
            subnet = ipam.get("Subnet")
            if subnet and not ours and any(ipaddress.ip_network(subnet).overlaps(s) for s in subnets):
                raise ValueError("another Docker network overlaps the production address plan")


def containers(values, env):
    ids = execute(["docker", "ps", "-aq", "--no-trunc", "--filter", "label=com.docker.compose.project=" + profile.PROJECT], env).split()
    items = json.loads(execute(["docker", "inspect", *ids], env)) if ids else []
    for item in items:
        role = (item.get("Config", {}).get("Labels") or {}).get("com.docker.compose.service")
        if item["Name"].lstrip("/") != profile.PROJECT + "-" + str(role) + "-1":
            raise ValueError("unexpected production container name")
        owned(item, values["OWNER_ID"], "container", role)
    return items


def rendered(values, state_dir, env):
    base = base_command(state_dir)
    config = json.loads(execute(base + ["config", "--format", "json"], env))

    def inspect(image):
        return json.loads(execute(["docker", "image", "inspect", "--platform", "linux/amd64", image], env))[0]

    validate(config, values, state_dir, inspect)
    return base, config


def main():
    if len(sys.argv) < 3:
        raise ValueError(__doc__.strip().splitlines()[2])
    action, state_dir = sys.argv[1], Path(sys.argv[2])
    if action == "init":
        if len(sys.argv) != 5:
            raise ValueError("init needs state path, immutable core image and console host")
        profile.init(state_dir, sys.argv[3], sys.argv[4])
        print("Private production state created. Place the reviewed owner files listed in README before validate; nothing secret was printed.")
        return
    if action not in ("validate", "up", "stop", "status") or len(sys.argv) != 3:
        raise ValueError("unsupported action or extra argument; overlays refused")
    values, subnets = profile.load(state_dir)
    env = engine(values, state_dir)
    if action in ("stop", "status"):
        items = containers(values, env)
        if action == "stop" and items:
            execute(["docker", "stop", "--time", "15", *[x["Id"] for x in items]], env, timeout=100)
            print("Owned production services stopped; volumes, keys and data retained.")
        else:
            print(json.dumps([{"service": x["Config"]["Labels"]["com.docker.compose.service"], "status": x["State"]["Status"],
                               "health": x["State"].get("Health", {}).get("Status")} for x in items]))
        return
    sso_files(values, state_dir)
    mcp_socket_dir()
    origin_handshake(state_dir, values["CONSOLE_HOST"])
    base, config = rendered(values, state_dir, env)
    preflight(config, values, subnets, env)
    mcp = "MCP remote read-only over SSH socket" if values.get("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true" else "MCP off"
    amanda = "Amanda manual submission enabled" if values.get(profile.AMANDA) == "true" else "Amanda submission disabled"
    print("Production profile validated: no host ports, tunnel-only origin, general SMTP disabled, " + amanda + ", " + mcp + ".")
    if action == "up":
        execute(base + ["up", "-d", "--force-recreate", "--wait", "--wait-timeout", "180"], env, timeout=240)
        print("Production services healthy. Check the remote tunnel ingress and Access applications with check_remote.py before announcing the URL.")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("Production operation refused: " + str(error), file=sys.stderr)
        sys.exit(1)
