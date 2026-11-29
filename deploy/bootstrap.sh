#!/bin/sh
# LEGACY source-layout initializer only; NOT for current Compose-only deployment.
# Current state lives outside the service folder; see deploy/README.md.
# Requires explicit KINDLESYNCER_LEGACY_BOOTSTRAP=1 if intentionally reused.
# Never enable shell tracing or print generated secrets.
set +x
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$project_dir"
exec python3 - <<'PY'
import os
import secrets
import stat
import sys


def fail(message):
    print("bootstrap: " + message, file=sys.stderr)
    sys.exit(1)


if os.environ.get("KINDLESYNCER_LEGACY_BOOTSTRAP") != "1":
    fail("legacy bootstrap disabled; current Compose-only deployment must preserve external state")
if os.geteuid() != 0:
    fail("run with sudo from the non-root deployment account")
try:
    owner_uid = int(os.environ["SUDO_UID"])
    owner_gid = int(os.environ["SUDO_GID"])
except (KeyError, ValueError):
    fail("SUDO_UID and SUDO_GID must identify the deployment account")
if owner_uid <= 0 or owner_gid < 0:
    fail("invoke sudo from a non-root deployment account")
if os.stat(".").st_uid != owner_uid:
    fail("project directory must be owned by the invoking deployment account")
if not stat.S_ISREG(os.lstat("compose.yaml").st_mode):
    fail("expected a regular compose.yaml in the project directory")

# Fail closed even for dangling symlinks or a partially completed prior run.
# Bootstrap is intentionally not an update, rotation, or repair mechanism.
for path in (".env", "data", "secrets"):
    if os.path.lexists(path):
        fail(path + " already exists; refusing to overwrite or change ownership")

os.umask(0o077)


def private_file(path, payload, uid, gid):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    try:
        with os.fdopen(fd, "wb") as out:
            out.write(payload)
            out.flush()
            os.fchmod(out.fileno(), 0o600)
            os.fchown(out.fileno(), uid, gid)
            os.fsync(out.fileno())
    except BaseException:
        # Leave partial state in place; never silently replace a generated key.
        raise


try:
    os.mkdir("data", 0o700)
    os.mkdir("secrets", 0o700)
    private_file("secrets/master.key", os.urandom(32), 10001, 10001)
    private_file(".env", b"KINDLESYNCER_API_TOKEN=" + secrets.token_hex(32).encode("ascii") + b"\n", owner_uid, owner_gid)
    os.chown("data", 10001, 10001)
    os.chown("secrets", 10001, 10001)
    for path in ("data", "secrets", "."):
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
except Exception:
    fail("initialization failed; partial private state may remain. Inspect locally; do not blindly rerun or delete keys")

print("bootstrap: initialized private .env, data/, and secrets/master.key; no secret values displayed")
PY
