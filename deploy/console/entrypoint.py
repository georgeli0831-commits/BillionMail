#!/usr/bin/env python3
"""No application execution before the shared guard namespace is attested."""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys

STATE = Path("/run/console-guard")


def read(name):
    path = STATE / name
    mode = path.lstat()
    if not stat.S_ISREG(mode.st_mode) or mode.st_uid != 0 or mode.st_mode & 0o077:
        raise RuntimeError("invalid guard state permissions")
    return json.loads(path.read_text())


def semantic(value):
    if isinstance(value, list):
        return [semantic(item) for item in value if not (isinstance(item, dict) and "metainfo" in item)]
    if isinstance(value, dict):
        return {key: semantic(item) for key, item in value.items() if key not in {"handle", "index", "packets", "bytes"}}
    return value


try:
    if os.environ.get("BILLIONMAIL_MAIL_DELIVERY_ENABLED") != "false":
        raise RuntimeError("console requires explicit delivery=false")
    ready, expected = read("ready.json"), read("expected.json")
    if set(ready) != {"netns_inode", "rules_sha256", "generation", "policy", "delivery_enabled"} or not re.fullmatch(r"[0-9a-f]{32}", ready.get("generation", "")):
        raise RuntimeError("invalid guard marker")
    expected_hash = hashlib.sha256(json.dumps(semantic(expected), sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    if ready.get("policy") != "console-v1" or ready.get("delivery_enabled") is not False or ready.get("netns_inode") != os.stat("/proc/self/ns/net").st_ino:
        raise RuntimeError("guard namespace mismatch")
    if ready.get("rules_sha256") != expected_hash:
        raise RuntimeError("guard snapshot mismatch")
    os.chdir("/opt/billionmail/core")
    os.execv("/opt/billionmail/core/billionmail", ["/opt/billionmail/core/billionmail"])
except Exception as error:
    print("console startup refused: " + str(error), file=sys.stderr)
    sys.exit(1)
