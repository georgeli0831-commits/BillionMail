"""Disposable, internal-network-only Docker utilities for the B1 SMTP fixture."""
import ipaddress
import json
import subprocess

IMAGE = "billionmail/postfix@sha256:870656c055c83f4e4b83fcd4c2f9cecfbcd0d8e3a963ab7d0c9c88bd6b348342"


def docker(*args, check=True, timeout=30, data=None):
    result = subprocess.run(["docker", *args], input=data, text=True,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
    if check and result.returncode:
        raise RuntimeError("Docker fixture command failed: " + result.stderr[-3000:])
    return result


def internal_network(name, run_id):
    ids = docker("network", "ls", "-q").stdout.split()
    networks = json.loads(docker("network", "inspect", *ids).stdout) if ids else []
    used = [ipaddress.ip_network(item["Subnet"]) for network in networks
            for item in (network.get("IPAM", {}).get("Config") or []) if item.get("Subnet")]
    for subnet in ["172.29.253.0/24", "172.30.253.0/24", "172.31.253.0/24"]:
        block = ipaddress.ip_network(subnet)
        if any(item.version == 4 and item.overlaps(block) for item in used):
            continue
        docker("network", "create", "--internal", "--subnet", subnet,
               "--label", "okwhip.b1.run=" + run_id, name)
        actual = json.loads(docker("network", "inspect", name).stdout)[0]
        if actual.get("Internal") is not True:
            raise RuntimeError("fixture network is not internal")
        return str(block.network_address + 10), str(block.network_address + 11)
    raise RuntimeError("no conflict-free internal fixture subnet")


def remove_owned(name, run_id):
    result = docker("inspect", name, check=False)
    if result.returncode:
        return
    info = json.loads(result.stdout)[0]
    if info.get("Config", {}).get("Labels", {}).get("okwhip.b1.run") != run_id:
        raise RuntimeError("refusing to remove a foreign fixture container")
    docker("rm", "-f", "-v", name)


def isolation_witness(names, network):
    actual = json.loads(docker("network", "inspect", network).stdout)[0]
    if actual.get("Internal") is not True:
        raise RuntimeError("fixture network must remain internal")
    witness = {"internal": True, "ipam": actual["IPAM"], "containers": []}
    for name in names:
        item = json.loads(docker("inspect", name).stdout)[0]
        host = item["HostConfig"]
        if list(item["NetworkSettings"]["Networks"]) != [network] or host["Privileged"]:
            raise RuntimeError("fixture container isolation mismatch")
        if host.get("PortBindings") or item["NetworkSettings"].get("Ports"):
            raise RuntimeError("fixture must not publish ports")
        if any(cap in (host.get("CapAdd") or []) for cap in ["NET_ADMIN", "NET_RAW"]):
            raise RuntimeError("fixture forbidden capability")
        if any(mount["Destination"] not in ["/fixture", "/fixture-sink"] for mount in item["Mounts"]):
            raise RuntimeError("fixture unexpected mount")
        witness["containers"].append({"name": name, "network_mode": host["NetworkMode"],
            "privileged": host["Privileged"], "port_bindings": host.get("PortBindings"),
            "cap_add": host.get("CapAdd"), "cap_drop": host.get("CapDrop"),
            "security_opt": host.get("SecurityOpt"),
            "mount_destinations": [mount["Destination"] for mount in item["Mounts"]]})
    return witness


def stock_master():
    content = docker("run", "--rm", "--pull=never", "--network", "none", "--platform", "linux/amd64",
                     "--entrypoint", "/bin/cat", IMAGE, "/usr/share/postfix/master.cf.dist").stdout
    # Remove inbound inet listeners; retain only original local queue machinery.
    lines, skip = [], False
    for line in content.splitlines():
        if line and not line[0].isspace() and not line.startswith("#"):
            fields = line.split()
            skip = len(fields) > 1 and fields[1] == "inet"
        if not skip:
            lines.append(line)
    return "\n".join(lines) + "\n"


def main_config(transport):
    route = transport["service_name"] + ":[" + transport["host"] + "]:" + transport["port"]
    return "\n".join([
        "compatibility_level = 3.6", "myhostname = postfix.fixture.invalid", "myorigin = fixture.invalid",
        "mydestination =", "inet_interfaces = loopback-only", "inet_protocols = ipv4",
        "alias_maps =", "alias_database =", "relay_domains =", "mynetworks = 127.0.0.0/8",
        "relayhost = [" + transport["host"] + "]:" + transport["port"],
        "default_transport = " + route, "relay_transport = " + route,
        "smtp_host_lookup = native",
        "smtp_sasl_password_maps = hash:/etc/postfix/fixture_sasl",
        "smtp_sasl_auth_enable = yes", "smtp_tls_loglevel = 1",
        "smtp_connection_cache_on_demand = no", "smtp_connect_timeout = 3s",
        "smtp_helo_timeout = 3s", "smtp_starttls_timeout = 3s", "smtp_mail_timeout = 3s",
        "smtp_rcpt_timeout = 3s", "smtp_data_init_timeout = 3s", "smtp_data_xfer_timeout = 3s",
        "maximal_queue_lifetime = 1h", "bounce_queue_lifetime = 1h",
        "minimal_backoff_time = 60s", "maximal_backoff_time = 60s", "queue_run_delay = 60s",
        "maillog_file = /dev/stdout", "local_transport = error:local delivery disabled",
    ]) + "\n"


START = """set -eu
cp /fixture/main.cf /etc/postfix/main.cf
cp /fixture/master.cf /etc/postfix/master.cf
cp /fixture/ca.pem /etc/ssl/certs/ca-certificates.crt
cp /fixture/sasl /etc/postfix/fixture_sasl
chmod 600 /etc/postfix/fixture_sasl
postmap /etc/postfix/fixture_sasl
postconf -M > /fixture/observed-master.txt
postconf -P > /fixture/observed-parameters.txt
postconf -h mail_version > /fixture/postfix-version.txt
postfix check
exec postfix start-fg
"""
