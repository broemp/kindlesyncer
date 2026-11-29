#!/usr/bin/env python3
"""Manage only kindlesyncer's local file-provider router/service, never defaults.

Use check before an accepted cutover; migrate-direct replaces only the known old
upstream. Requires host python3 + PyYAML. No credentials or shared config output.
"""
import argparse
import copy
import fcntl
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile

import yaml

NAME = "kindlesyncer-local"
HOST = "kindlesyncer.broe.me"
ALIAS = "kindlesyncer-private-backend"
ROOT = Path(__file__).resolve().parent
DEFAULT = Path("/mnt/apps/v2/core/traefik/dynamic.yml")
LEGACY_SERVICE = {"loadBalancer": {"passHostHeader": True, "servers": [{"url": "http://172.18.0.1:18081"}]}}
DIRECT_SERVICE = {"loadBalancer": {"passHostHeader": True, "servers": [{"url": "http://" + ALIAS + ":18080"}]}}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def docker(*args):
    return subprocess.run(["docker", *args], check=True, capture_output=True, text=True, timeout=15).stdout.strip()


def validate_topology(path, existing, fragment):
    static = yaml.safe_load(path.with_name("traefik.yml").read_text())
    entries = static.get("entryPoints", {})
    local = entries.get("https", {})
    require(local.get("address") == ":443", "local HTTPS entrypoint changed")
    require("local-ipwhitelist@file" in local.get("http", {}).get("middlewares", []), "local entrypoint allowlist missing")
    require(entries.get("external-https", {}).get("address") == ":8443", "local/public entrypoints changed")
    provider = static.get("providers", {}).get("file", {})
    require(provider.get("filename") == "/etc/traefik/dynamic.yml" and provider.get("watch") is True, "watched file provider changed")
    ranges = existing.get("http", {}).get("middlewares", {}).get("local-ipwhitelist", {}).get("ipAllowList", {}).get("sourceRange", [])
    require(set(ranges) == {"127.0.0.1/32", "10.0.0.0/22", "172.18.0.0/16"}, "local allowlist changed; never weaken it")
    require(set(fragment) == {"http"} and set(fragment["http"]) == {"routers", "services"}, "unexpected fragment sections")
    require(set(fragment["http"]["routers"]) == {NAME} and set(fragment["http"]["services"]) == {NAME}, "unexpected fragment entries")
    require(fragment["http"]["routers"][NAME] == {"entryPoints": ["https"], "rule": "Host(`" + HOST + "`)", "service": NAME, "middlewares": ["local-ipwhitelist@file"], "tls": {}}, "route must remain local HTTPS only")
    require(fragment["http"]["services"][NAME] == DIRECT_SERVICE, "backend must be the direct Docker DNS alias")
    endpoint = json.loads(docker("inspect", "--format", "{{json .NetworkSettings.Networks}}", "traefik"))
    require("traefik" in endpoint, "Traefik is not on its verified network")
    network = json.loads(docker("network", "inspect", "traefik"))[0]
    require(network["Name"] == "traefik" and network["Driver"] == "bridge", "external Traefik bridge changed")
    owners = []
    for cid in network.get("Containers", {}):
        info = json.loads(docker("inspect", "--format", "{{json .NetworkSettings.Networks}}", cid)).get("traefik", {})
        if ALIAS in (info.get("Aliases") or []) or ALIAS in (info.get("DNSNames") or []):
            identity = docker("inspect", "--format", '{{.Name}} {{index .Config.Labels "com.docker.compose.project"}} {{index .Config.Labels "com.docker.compose.service"}}', cid)
            require(identity == "/kindlesyncer-kindlesyncer-1 kindlesyncer kindlesyncer", "Docker DNS alias belongs to another container")
            owners.append(cid)
    require(len(owners) <= 1, "Docker DNS alias is ambiguous")
    return bool(owners)


def block(section, entry):
    payload = yaml.safe_dump({NAME: entry}, sort_keys=False)
    return "    # BEGIN kindlesyncer-local " + section + "\n" + "".join("    " + line + "\n" for line in payload.splitlines()) + "    # END kindlesyncer-local " + section + "\n"


def private_backup(path, before, metadata, suffix):
    backup = path.with_name(".kindlesyncer-dynamic." + suffix + ".yml")
    if backup.exists() or backup.is_symlink():
        info = backup.lstat()
        require(stat.S_ISREG(info.st_mode) and stat.S_IMODE(info.st_mode) == 0o600 and (info.st_uid, info.st_gid) == (metadata.st_uid, metadata.st_gid), "existing backup metadata differs")
        require(backup.read_text() == before, "existing backup differs; preserve it and review")
    else:
        fd = os.open(backup, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "w") as out:
            if os.geteuid() == 0:
                os.fchown(out.fileno(), metadata.st_uid, metadata.st_gid)
            out.write(before)
            out.flush()
            os.fsync(out.fileno())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["check", "install", "migrate-direct", "rollback-direct", "remove"])
    parser.add_argument("--file", type=Path, default=DEFAULT)
    args = parser.parse_args()
    path = args.file
    require(path == DEFAULT and not path.is_symlink() and path.is_file(), "only the regular verified Artemis watched file is supported")
    fragment = yaml.safe_load((ROOT / "traefik-local.yaml").read_text())
    with path.open("r") as current:
        fcntl.flock(current, fcntl.LOCK_EX)
        before = current.read()
        metadata = os.fstat(current.fileno())
        existing = yaml.safe_load(before)
        alias_ready = validate_topology(path, existing, fragment)
        router = fragment["http"]["routers"][NAME]
        current_router = existing.get("http", {}).get("routers", {}).get(NAME)
        current_service = existing.get("http", {}).get("services", {}).get(NAME)
        if args.action == "migrate-direct":
            require(current_router == router and current_service in (LEGACY_SERVICE, DIRECT_SERVICE), "unexpected existing route; refusing migration")
        if args.action == "rollback-direct":
            require(current_router == router and current_service == DIRECT_SERVICE, "unexpected direct route; refusing rollback")
            backup = path.with_name(".kindlesyncer-dynamic.before-direct-network.yml")
            require(not backup.is_symlink() and backup.is_file(), "private pre-cutover route backup missing")
            saved_metadata = backup.stat()
            require(stat.S_IMODE(saved_metadata.st_mode) == 0o600 and (saved_metadata.st_uid, saved_metadata.st_gid) == (metadata.st_uid, metadata.st_gid), "private pre-cutover backup metadata differs")
            saved = yaml.safe_load(backup.read_text()).get("http", {})
            require(saved.get("routers", {}).get(NAME) == router and saved.get("services", {}).get(NAME) == LEGACY_SERVICE, "pre-cutover owned route differs")
        if args.action in ("install", "migrate-direct"):
            require(alias_ready, "start the accepted bridged app with its unique alias before routing")
        expected = copy.deepcopy(existing)
        updated = before
        for section in ("routers", "services"):
            entries = existing.get("http", {}).get(section, {})
            entry = fragment["http"][section][NAME]
            previous = entries.get(NAME)
            if args.action == "rollback-direct" and section == "services":
                entry = LEGACY_SERVICE
            if previous is not None:
                require(previous == fragment["http"][section][NAME] or (section == "services" and previous == LEGACY_SERVICE), "conflicting owned route")
                marker = block(section, previous)
                require(updated.count(marker) == 1, "owned marker missing or altered")
                if args.action == "remove":
                    del expected["http"][section][NAME]
                    updated = updated.replace(marker, "", 1)
                elif previous != entry:
                    require(args.action in ("check", "migrate-direct", "rollback-direct"), "use explicit migrate-direct for old upstream")
                    expected["http"][section][NAME] = entry
                    updated = updated.replace(marker, block(section, entry), 1)
            else:
                require(args.action in ("check", "install"), "owned route missing")
                if section == "routers":
                    require(not any(HOST in r.get("rule", "") for r in entries.values()), "hostname already routed")
                heading = "  " + section + ":\n"
                require(updated.count(heading) == 1, "unexpected shared YAML structure")
                expected["http"][section][NAME] = entry
                updated = updated.replace(heading, heading + block(section, entry), 1)
        require(yaml.safe_load(updated) == expected, "unexpected unrelated configuration change")
        if args.action == "check":
            print("private direct-route plan validated; no changes; alias_ready=" + str(alias_ready).lower())
            return
        if updated == before:
            print("owned direct route already installed; no changes")
            return
        if args.action in ("install", "migrate-direct"):
            private_backup(path, before, metadata, "before-direct-network" if args.action == "migrate-direct" else "before-local-route")
        temporary = None
        try:
            with tempfile.NamedTemporaryFile("w", dir=path.parent, prefix=".kindlesyncer-route-", delete=False) as out:
                temporary = Path(out.name)
                os.fchmod(out.fileno(), stat.S_IMODE(metadata.st_mode))
                if os.geteuid() == 0:
                    os.fchown(out.fileno(), metadata.st_uid, metadata.st_gid)
                else:
                    require((os.geteuid(), os.getegid()) == (metadata.st_uid, metadata.st_gid), "run with sudo to preserve shared ownership")
                out.write(updated)
                out.flush()
                os.fsync(out.fileno())
            require(path.read_text() == before and path.stat().st_ino == metadata.st_ino, "shared config changed concurrently")
            os.replace(temporary, path)
            temporary = None
            fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        finally:
            if temporary is not None:
                temporary.unlink(missing_ok=True)
        print("owned route " + args.action + " complete; unrelated shared configuration unchanged")


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as error:
        raise SystemExit("local-route operation blocked: " + str(error))
    except Exception:
        raise SystemExit("local-route operation failed; inspect only relevant metadata")
