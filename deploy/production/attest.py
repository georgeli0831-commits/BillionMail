"""Shared pre-exec attestation of a production guard; no network fallback.

Okwhip modification, 2026-11-30.
"""
import hashlib
import json
import os
import re
import stat
from pathlib import Path

GUARD_STATE = Path("/run/production-guard")
POLICY = "production-v1"
READY_FIELDS = {"netns_inode", "rules_sha256", "generation", "policy", "role", "delivery_enabled",
                "interfaces", "broker_ipv4", "broker_port"}


def private(path, size=None, pattern=None, mode=None):
    item = path.lstat()
    if not stat.S_ISREG(item.st_mode) or item.st_mode & 0o077:
        raise ValueError("private regular file required")
    if mode is not None and stat.S_IMODE(item.st_mode) != mode:
        raise ValueError("unexpected private file mode")
    data = path.read_bytes()
    if size is not None and len(data) != size or pattern and not re.fullmatch(pattern, data):
        raise ValueError("invalid private material")
    return data


def semantic(value):
    if isinstance(value, list):
        return [semantic(x) for x in value if not isinstance(x, dict) or "metainfo" not in x]
    if isinstance(value, dict):
        return {k: semantic(v) for k, v in value.items() if k not in ("handle", "index", "packets", "bytes")}
    return value


def guard(role, state=GUARD_STATE):
    """Refuse unless this process shares the named guard's verified namespace."""
    ready = json.loads(private(state / "ready.json"))
    expected = json.loads(private(state / "expected.json"))
    if set(ready) != READY_FIELDS or ready["policy"] != POLICY or ready["role"] != role or ready["delivery_enabled"] is not False:
        raise ValueError("guard profile mismatch")
    if ready["netns_inode"] != os.stat("/proc/self/ns/net").st_ino or not re.fullmatch("[0-9a-f]{32}", ready["generation"]):
        raise ValueError("guard namespace mismatch")
    digest = hashlib.sha256(json.dumps(semantic(expected), sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    if digest != ready["rules_sha256"] or ready["broker_port"] != 8088:
        raise ValueError("guard snapshot mismatch")
    return ready
