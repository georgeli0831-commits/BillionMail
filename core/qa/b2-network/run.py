#!/usr/bin/env python3
"""Own-resource-only disconnected Docker namespace acceptance; no host firewall."""
import hashlib
import importlib.util
import ipaddress
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import uuid

REPO = Path(__file__).resolve().parents[3]
OUT = REPO.parents[2] / "artifacts/b2-network-validation"
TOKEN = uuid.uuid4().hex[:12]
LABEL = "okwhip.b2-fixture=" + TOKEN
NAMES = {kind: "okwhip-b2-" + kind + "-" + TOKEN for kind in ("network", "state")}
ENV = {"CONSOLE_IPV4": "172.29.254.12", "CONSOLE_IPV6": "fd2a:7c19:35::12",
       "REDIS_IPV4": "172.29.254.11", "REDIS_IPV6": "fd2a:7c19:35::11",
       "CONSOLE_GATEWAY4": "172.29.254.1", "CONSOLE_GATEWAY6": "fd2a:7c19:35::1",
       "BILLIONMAIL_MAIL_DELIVERY_ENABLED": "false", "PROBE_PORT": "62017"}
CONTAINERS = []
CREATED = []
RESULT = {"scope": "local disconnected guard fixture, no mail/app daemon", "server_changes": False,
          "host_network_used": False, "host_firewall_changed": False, "provider_calls": False}
ENGINE_ENV = None


def call(args, check=True, timeout=60):
    run = subprocess.run(args, capture_output=True, text=True, timeout=timeout, env=ENGINE_ENV)
    if check and run.returncode:
        raise RuntimeError("fixture command failed: " + " ".join(args[:3]) + ": " + run.stderr[-1500:])
    return run


def save(name, value):
    (OUT / name).write_text(json.dumps(value, indent=2) + "\n")


def exec_json(container, args):
    return json.loads(call(["docker", "exec", container, *args]).stdout)


def sink_stats(sink):
    return exec_json(sink, ["python3", "-c", "import json,urllib.request; print(urllib.request.urlopen('http://127.0.0.1:18080').read().decode())"])


def http(sink, path, ipv6=False):
    address = "[" + ENV["CONSOLE_IPV6"] + "]" if ipv6 else ENV["CONSOLE_IPV4"]
    code = "import urllib.request;op=urllib.request.build_opener(urllib.request.ProxyHandler({}));print(op.open('http://" + address + path + "',timeout=3).read().decode())"
    return exec_json(sink, ["python3", "-c", code])


def create(image, args, entry, arguments):
    command = ["docker", "create", "--pull=never", "--platform", "linux/amd64", "--label", LABEL,
               "--read-only", "--tmpfs", "/tmp:rw,noexec,nosuid,size=32m", "--cap-drop", "ALL",
               "--security-opt", "no-new-privileges", "--no-healthcheck"]
    for key, value in ENV.items():
        command += ["--env", key + "=" + value]
    cid = call(command + args + ["--entrypoint", entry, image, *arguments]).stdout.strip()
    CONTAINERS.append(cid)
    call(["docker", "start", cid])
    return cid


def wrapper(probe, extra=None):
    command = ["docker", "exec"]
    if extra:
        command += ["-e", "BILLIONMAIL_MAIL_DELIVERY_ENABLED=" + extra]
    return call(command + [probe, "python3", "/qa/entrypoint.py"], check=False)


def install(guard):
    call(["docker", "exec", guard, "python3", "/guard/guard.py", "install"])
    call(["docker", "exec", guard, "python3", "/guard/guard.py", "health"])


try:
    OUT.mkdir(parents=True, exist_ok=True)
    spec = importlib.util.spec_from_file_location("console_launch", REPO / "deploy/console/launch.py")
    launcher = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(launcher)
    ENGINE_ENV = launcher.local_engine({}, Path("/dev/null"))
    RESULT["docker_endpoint_transport"] = "frozen-local-unix"
    networks = json.loads(call(["docker", "network", "inspect", *call(["docker", "network", "ls", "-q"]).stdout.split()]).stdout)
    for network in networks:
        for entry in network.get("IPAM", {}).get("Config") or []:
            if "Subnet" not in entry:
                continue
            allocated = ipaddress.ip_network(entry["Subnet"])
            target = ipaddress.ip_network("172.29.254.0/24" if allocated.version == 4 else "fd2a:7c19:35::/64")
            assert not allocated.overlaps(target), "fixture subnet conflict"
    call(["docker", "build", "--platform", "linux/amd64", "-t", "okwhip-console-guard:b2-local-20261130", str(REPO / "Dockerfiles/console-guard")], timeout=300)
    guard_info = json.loads(call(["docker", "image", "inspect", "--platform", "linux/amd64", "okwhip-console-guard:b2-local-20261130"]).stdout)[0]
    guard_image = guard_info["RepoDigests"][0]
    save("guard-image-inspect.json", guard_info)
    context = OUT / "fixture-build-context"
    context.mkdir(exist_ok=True)
    for name in ("sink.py", "probe.py", "Dockerfile"):
        shutil.copyfile(REPO / "core/qa/b2-network" / name, context / name)
    shutil.copyfile(REPO / "deploy/console/entrypoint.py", context / "entrypoint.py")
    call(["docker", "build", "--platform", "linux/amd64",
          "-t", "okwhip-b2-probe:" + TOKEN, str(context)], timeout=300)
    probe_info = json.loads(call(["docker", "image", "inspect", "--platform", "linux/amd64", "okwhip-b2-probe:" + TOKEN]).stdout)[0]
    probe_image = probe_info["RepoDigests"][0]
    RESULT.update(guard_image=guard_image, fixture_image=probe_image)
    call(["docker", "network", "create", "--label", LABEL, "--internal", "--ipv6", "--subnet", "172.29.254.0/24", "--gateway", ENV["CONSOLE_GATEWAY4"],
          "--subnet", "fd2a:7c19:35::/64", "--gateway", ENV["CONSOLE_GATEWAY6"], NAMES["network"]])
    CREATED.append(("network", NAMES["network"]))
    call(["docker", "volume", "create", "--label", LABEL, NAMES["state"]])
    CREATED.append(("volume", NAMES["state"]))
    sink = create(probe_image, ["--network", NAMES["network"], "--ip", ENV["REDIS_IPV4"], "--ip6", ENV["REDIS_IPV6"], "--cap-add", "NET_BIND_SERVICE"], "python3", ["/qa/sink.py"])
    guard = create(guard_image, ["--network", NAMES["network"], "--ip", ENV["CONSOLE_IPV4"], "--ip6", ENV["CONSOLE_IPV6"], "--cap-add", "NET_ADMIN",
                               "--mount", "type=volume,src=" + NAMES["state"] + ",dst=/run/console-guard"], "python3", ["-c", "import time;time.sleep(600)"])
    probe = create(probe_image, ["--network", "container:" + guard, "--cap-add", "NET_BIND_SERVICE", "--mount", "type=volume,src=" + NAMES["state"] + ",dst=/run/console-guard,readonly"], "python3", ["/qa/probe.py", "serve"])
    time.sleep(1)
    missing = wrapper(probe)
    assert missing.returncode == 1 and "FIXTURE_BINARY_EXECUTED" not in missing.stdout
    positive = exec_json(probe, ["python3", "/qa/probe.py", "matrix"])
    assert len(positive) == 14 and all(item["connected"] for item in positive)
    RESULT["positive"] = positive
    assert http(sink, "/hold/start")["held"] == 2
    baseline = sink_stats(sink)
    RESULT["sink_before"] = baseline
    install(guard)
    counters_before = exec_json(guard, ["python3", "/guard/guard.py", "counters"])
    negative = exec_json(probe, ["python3", "/qa/probe.py", "matrix"])
    assert all(not item["connected"] for item in negative)
    RESULT["negative"] = negative
    assert http(sink, "/hold/after")["attempted_after"] == 2
    redis = exec_json(probe, ["python3", "/qa/probe.py", "redis"])
    assert redis == ["PONG", "PONG"] and http(sink, "/")["http"] == "ok" and http(sink, "/", ipv6=True)["http"] == "ok"
    RESULT.update(redis=redis, http_response=True)
    gateway_before = exec_json(guard, ["python3", "/guard/guard.py", "counters"])
    gateway_dns = exec_json(probe, ["python3", "/qa/probe.py", "gateway-dns"])
    assert all(not item.get("connected", item.get("replied", True)) for item in gateway_dns)
    gateway_after = exec_json(guard, ["python3", "/guard/guard.py", "counters"])
    for counter in ("out_tcp4_drop", "out_tcp6_drop", "out_udp4_drop", "out_udp6_drop"):
        assert gateway_after[counter] > gateway_before[counter]
    time.sleep(1)
    final = sink_stats(sink)
    assert final["pid"] == baseline["pid"]
    for family in ("ipv4", "ipv6"):
        for port, counts in baseline["counters"][family].items():
            if port != "6379":
                assert final["counters"][family][port] == counts
    counters_after = exec_json(guard, ["python3", "/guard/guard.py", "counters"])
    assert counters_after["out_tcp4_drop"] > counters_before["out_tcp4_drop"] and counters_after["out_tcp6_drop"] > counters_before["out_tcp6_drop"]
    assert counters_after["out_udp4_drop"] > counters_before["out_udp4_drop"]
    allowed = wrapper(probe)
    assert allowed.returncode == 0 and allowed.stdout.strip() == "FIXTURE_BINARY_EXECUTED"
    bad_flag = wrapper(probe, "true")
    assert bad_flag.returncode == 1 and "explicit delivery=false" in bad_flag.stderr
    for field, value in (("netns_inode", -1), ("rules_sha256", "0" * 64)):
        code = "import json,pathlib;p=pathlib.Path('/run/console-guard/ready.json');d=json.loads(p.read_text());d[" + repr(field) + "]=" + repr(value) + ";p.write_text(json.dumps(d))"
        call(["docker", "exec", guard, "python3", "-c", code])
        rejected = wrapper(probe)
        assert rejected.returncode == 1 and "FIXTURE_BINARY_EXECUTED" not in rejected.stdout
        install(guard)
    call(["docker", "exec", guard, "nft", "add", "rule", "inet", "okwhip_console_guard", "output", "counter"])
    tampered = call(["docker", "exec", guard, "python3", "/guard/guard.py", "health"], check=False)
    assert tampered.returncode == 1 and "rules changed" in tampered.stderr
    assert wrapper(probe).returncode == 1
    install(guard)
    assert wrapper(probe).returncode == 0
    RESULT.update(status="local_namespace_policy_passed", positive=positive, negative=negative,
                  sink_before=baseline, sink_after=final, counters_before=counters_before, counters_after=counters_after,
                  gateway_dns=gateway_dns, redis=redis, http_response=True,
                  gateway_counters_before=gateway_before, gateway_counters_after=gateway_after,
                  invalid_marker_flag_or_rules_refused=True, valid_marker_executes_fixture_only=True,
                  forward_scope="default-drop rule attested, no separate routed forwarding positive fixture",
                  whole_application_started=False)
    for name, cid in (("guard", guard), ("probe", probe), ("sink", sink)):
        save(name + "-container.json", json.loads(call(["docker", "inspect", cid]).stdout)[0])
except Exception as error:
    RESULT.update(status="failed", error=str(error))
    raise
finally:
    RESULT["cleanup"] = []
    for cid in reversed(CONTAINERS):
        RESULT["cleanup"].append({"kind": "container", "id": cid, "removed": call(["docker", "rm", "-f", "-v", cid], check=False).returncode == 0})
    for kind, name in reversed(CREATED):
        RESULT["cleanup"].append({"kind": kind, "name": name, "removed": call(["docker", kind, "rm", name], check=False).returncode == 0})
    RESULT["finished_at_utc"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    OUT.mkdir(parents=True, exist_ok=True)
    save("network-result.json", RESULT)
    print(json.dumps(RESULT, indent=2))
