#!/usr/bin/env python3
"""Actual Postfix TLS policy probes; synthetic MAIL is always refused before RCPT/DATA."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
import tempfile
import time
import uuid

from docker_fixture import IMAGE, START, docker, internal_network, isolation_witness, main_config, remove_owned, stock_master

REPO = Path(__file__).resolve().parents[3]
PROJECT = REPO.parents[2]
DEFAULT_OUT = PROJECT / "artifacts/b1-postfix-validation"
CASES = [
    ("matching-587", "valid", "587", "positive"),
    ("no-auth-advert-587", "no-auth-advert", "587", "no-downgrade"),
    ("unsupported-auth-587", "unsupported-auth", "587", "no-downgrade"),
    ("unknown-ca-587", "unknown-ca", "587", "identity-failure"),
    ("expired-587", "expired", "587", "identity-failure"),
    ("wrong-hostname-587", "wrong-hostname", "587", "identity-failure"),
    ("no-starttls-587", "no-starttls", "587", "identity-failure"),
    ("reject-starttls-587", "reject-starttls", "587", "identity-failure"),
    ("wrong-password-587", "wrong-password", "587", "auth-failure"),
    ("matching-465", "valid", "465", "positive"),
    ("no-auth-advert-465", "no-auth-advert", "465", "no-downgrade"),
    ("unsupported-auth-465", "unsupported-auth", "465", "no-downgrade"),
    ("wrong-hostname-465", "wrong-hostname", "465", "identity-failure"),
    ("none-2525", "valid", "2525", "none"),
]


def wait_for(callback, timeout=12):
    limit = time.monotonic() + timeout
    while time.monotonic() < limit:
        value = callback()
        if value:
            return value
        time.sleep(0.2)
    raise RuntimeError("fixture readiness/attempt timeout")


def read_state(path):
    try:
        return json.loads(path.read_text())
    except (FileNotFoundError, json.JSONDecodeError):
        return {}


def passed(state, expectation):
    if not state.get("connections") or state.get("data") or state.get("rcpt") or state.get("auth_before_tls"):
        return False
    if expectation == "positive":
        return state.get("auth_succeeded", 0) > 0 and state.get("mail", 0) > 0
    if expectation == "none":
        return state.get("tls_handshakes", 0) > 0 and state.get("auth", 0) == 0 and state.get("mail", 0) > 0
    if expectation == "auth-failure":
        return state.get("auth", 0) > 0 and state.get("auth_succeeded", 0) == 0 and state.get("mail", 0) == 0
    return state.get("auth", 0) == 0 and state.get("mail", 0) == 0


def run_case(case, transport, master, network, addresses, run_id, out, binary):
    name, mode, _, expectation = case
    prefix = "okw-b1-" + run_id + "-" + name
    sink_name, postfix_name = prefix + "-sink", prefix + "-postfix"
    case_out = out / name
    case_out.mkdir(parents=True, exist_ok=False)
    result = {"case": name, "mode": mode, "expectation": expectation, "pass": False}
    with tempfile.TemporaryDirectory(prefix="okwhip-b1-") as temporary:
        directory = Path(temporary)
        directory.chmod(0o700)
        state_path = directory / "sink-state.json"
        try:
            command = ["run", "-d", "--pull=never", "--platform", "linux/amd64", "--name", sink_name,
                       "--label", "okwhip.b1.run=" + run_id, "--network", network, "--ip", addresses[0],
                       "--cap-drop", "ALL", "--cap-add", "NET_BIND_SERVICE", "--read-only",
                       "--security-opt", "no-new-privileges", "--mount", "type=bind,src=" + str(directory) + ",dst=/fixture",
                       "--mount", "type=bind,src=" + str(binary) + ",dst=/fixture-sink,readonly",
                       "--entrypoint", "/fixture-sink", IMAGE,
                       "-host", transport["host"], "-port", transport["port"], "-mode", mode]
            if transport["port"] == "465":
                command.append("-implicit")
            docker(*command)
            wait_for(lambda: read_state(state_path).get("ready"))
            (directory / "main.cf").write_text(main_config(transport))
            (directory / "master.cf").write_text(master + "\n" + transport["service"])
            (directory / "sasl").write_text("[" + transport["host"] + "]:" + transport["port"] + " fixture-user:fixture-password\n")
            (directory / "sasl").chmod(0o600)
            caps = ["CHOWN", "DAC_OVERRIDE", "FOWNER", "KILL", "SETGID", "SETUID", "NET_BIND_SERVICE", "SYS_CHROOT"]
            command = ["run", "-d", "--pull=never", "--platform", "linux/amd64", "--name", postfix_name,
                       "--label", "okwhip.b1.run=" + run_id, "--network", network, "--ip", addresses[1],
                       "--add-host", transport["host"] + ":" + addresses[0], "--cap-drop", "ALL",
                       "--security-opt", "no-new-privileges", "--mount", "type=bind,src=" + str(directory) + ",dst=/fixture"]
            for cap in caps:
                command.extend(["--cap-add", cap])
            command.extend(["--entrypoint", "/bin/sh", IMAGE, "-c", START])
            docker(*command)
            wait_for(lambda: docker("exec", postfix_name, "postfix", "status", check=False).returncode == 0)
            isolation = isolation_witness([sink_name, postfix_name], network)
            (case_out / "isolation.json").write_text(json.dumps(isolation, indent=2) + "\n")
            observed = (directory / "observed-parameters.txt").read_text()
            for parameter in transport["parameters"]:
                key, value = parameter.removeprefix("-o ").split("=", 1)
                expected = transport["service_name"] + "/unix/" + key + " = " + value
                if expected not in observed.splitlines():
                    raise RuntimeError("actual Postfix parameter differs from source-generated service")
            fixture = "From: sender@sender.fixture.invalid\nTo: recipient@recipient.fixture.invalid\nSubject: synthetic B1 policy probe\n\nSynthetic queue only; remote MAIL is always refused.\n"
            docker("exec", "-i", postfix_name, "sendmail", "-f", "sender@sender.fixture.invalid", "recipient@recipient.fixture.invalid", data=fixture)
            # Wait for the SMTP attempt's terminal queue log, not merely TCP acceptance.
            def terminal_attempt():
                logs = docker("logs", postfix_name)
                return "status=deferred" in logs.stdout + logs.stderr
            wait_for(terminal_attempt)
            time.sleep(0.25)
            state = read_state(state_path)
            result.update(counters=state, **{"pass": passed(state, expectation)})
            result["postfix_version"] = (directory / "postfix-version.txt").read_text().strip()
            for file in ["observed-master.txt", "observed-parameters.txt"]:
                shutil.copy2(directory / file, case_out / file)
                result[file + "_sha256"] = hashlib.sha256((directory / file).read_bytes()).hexdigest()
            logs = docker("logs", postfix_name)
            (case_out / "postfix.log").write_text((logs.stdout + logs.stderr).replace("fixture-password", "<synthetic-password>"))
            result["generated_service_sha256"] = hashlib.sha256(transport["service"].encode()).hexdigest()
        except Exception as error:
            result["error"] = str(error)
            for container in [postfix_name, sink_name]:
                logs = docker("logs", container, check=False)
                (case_out / ("error-" + container.rsplit("-", 1)[-1] + ".log")).write_text(logs.stdout + logs.stderr)
        finally:
            result["counters"] = read_state(state_path)
            remove_owned(postfix_name, run_id)
            remove_owned(sink_name, run_id)
        (case_out / "result.json").write_text(json.dumps(result, indent=2) + "\n")
    return result


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source-json", type=Path, default=PROJECT / "artifacts/b1-validation/generated/postfix-tls-policy.json")
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT / ("run-" + uuid.uuid4().hex[:8]))
    parser.add_argument("--cases", default="")
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    raw = args.source_json.read_bytes()
    source = json.loads(raw)
    (args.out / "source-generated-policy.json").write_bytes(raw)
    transports = {item["port"]: item for item in source["transports"]}
    for transport in transports.values():
        if not transport["host"].endswith(".invalid") or transport["port"] not in ["587", "465", "2525"]:
            raise RuntimeError("only generated synthetic .invalid transports accepted")
    binary = DEFAULT_OUT / "sink-linux-amd64"
    if not binary.is_file():
        raise RuntimeError("build the static synthetic sink first")
    selected = set(args.cases.split(",")) if args.cases else None
    cases = [case for case in CASES if not selected or case[0] in selected]
    if not cases:
        raise RuntimeError("no fixture cases selected")
    run_id = uuid.uuid4().hex[:8]
    network = "okw-b1-" + run_id
    image = json.loads(docker("image", "inspect", "--platform", "linux/amd64", IMAGE).stdout)[0]
    witness = {key: image.get(key) for key in ["Id", "RepoDigests", "Os", "Architecture"]}
    if witness["Os"] != "linux" or witness["Architecture"] != "amd64":
        raise RuntimeError("fixture image architecture mismatch")
    results = []
    created = False
    try:
        addresses = internal_network(network, run_id)
        created = True
        master = stock_master()
        for case in cases:
            result = run_case(case, transports[case[2]], master, network, addresses, run_id, args.out, binary)
            results.append(result)
            print(json.dumps(result), flush=True)
    finally:
        if created:
            docker("network", "rm", network)
    leftovers = docker("ps", "-aq", "--filter", "label=okwhip.b1.run=" + run_id).stdout.strip()
    remaining = docker("network", "ls", "-q", "--filter", "label=okwhip.b1.run=" + run_id).stdout.strip()
    if leftovers or remaining:
        raise RuntimeError("fixture cleanup incomplete")
    summary = {"image": IMAGE, "image_inspect": witness, "platform": "linux/amd64", "source_json_sha256": hashlib.sha256(raw).hexdigest(),
               "runtime_network": "dedicated internal only; no ports/host network/socket/NET_ADMIN/NET_RAW",
               "cleanup_verified": True,
               "no_actual_delivery": True, "results": results, "pass": all(result["pass"] for result in results)}
    (args.out / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
    raise SystemExit(0 if summary["pass"] else 1)


if __name__ == "__main__":
    main()
