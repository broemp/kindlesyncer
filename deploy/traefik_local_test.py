#!/usr/bin/env python3
"""Offline fixtures only; never contacts Docker/SSH or shared configuration."""
import contextlib
import copy
import importlib.util
import io
import json
from pathlib import Path
import stat
import sys
import tempfile
import unittest
from unittest.mock import patch

import yaml

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("route", Path(__file__).with_name("traefik-local.py"))
route = importlib.util.module_from_spec(spec)
spec.loader.exec_module(route)


class DirectRouteTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="kindlesyncer-direct-route-test-")
        self.root = Path(self.temporary.name)
        self.path = self.root / "dynamic.yml"
        self.fragment = yaml.safe_load(Path(__file__).with_name("traefik-local.yaml").read_text())
        (self.root / "traefik-local.yaml").write_text(yaml.safe_dump(self.fragment, sort_keys=False))
        static = {"entryPoints": {"https": {"address": ":443", "http": {"middlewares": ["local-ipwhitelist@file"]}}, "external-https": {"address": ":8443"}}, "providers": {"file": {"filename": "/etc/traefik/dynamic.yml", "watch": True}}}
        (self.root / "traefik.yml").write_text(yaml.safe_dump(static))
        self.original = "http:\n  routers:\n    unrelated:\n      rule: Host(`unrelated.example.test`)\n      service: unrelated\n  services:\n    unrelated:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.1:80\n  middlewares:\n    local-ipwhitelist:\n      ipAllowList:\n        sourceRange: [127.0.0.1/32, 10.0.0.0/22, 172.18.0.0/16]\n# preserved unrelated comment\n"
        self.legacy = self.original.replace("  routers:\n", "  routers:\n" + route.block("routers", self.fragment["http"]["routers"][route.NAME])).replace("  services:\n", "  services:\n" + route.block("services", route.LEGACY_SERVICE))
        self.path.write_text(self.legacy)
        self.alias_ready = True
        self.alias_collision = False
        self.patches = [patch.object(route, "DEFAULT", self.path), patch.object(route, "ROOT", self.root), patch.object(route, "docker", self.docker)]
        for item in self.patches:
            item.start()

    def tearDown(self):
        for item in reversed(self.patches):
            item.stop()
        self.temporary.cleanup()

    def docker(self, *args):
        if args[:2] == ("network", "inspect"):
            return json.dumps([{"Name": "traefik", "Driver": "bridge", "Containers": {"fixture-app": {}} if self.alias_ready else {}}])
        if args[-1] == "traefik":
            return json.dumps({"traefik": {"IPAddress": "172.18.0.10"}})
        if ".Name" in args[2]:
            return "/unrelated wrong wrong" if self.alias_collision else "/kindlesyncer-kindlesyncer-1 kindlesyncer kindlesyncer"
        return json.dumps({"traefik": {"Aliases": [route.ALIAS]}})

    def run_action(self, action):
        with patch.object(sys, "argv", ["route", action, "--file", str(self.path)]), contextlib.redirect_stdout(io.StringIO()):
            route.main()

    def test_check_is_read_only_even_before_alias_exists(self):
        self.alias_ready = False
        self.run_action("check")
        self.assertEqual(self.path.read_text(), self.legacy)
        self.assertFalse(self.path.with_name(".kindlesyncer-dynamic.before-direct-network.yml").exists())

    def test_migration_idempotence_private_backup_and_exact_rollback(self):
        self.run_action("migrate-direct")
        direct = self.path.read_text()
        expected = yaml.safe_load(self.legacy)
        expected["http"]["services"][route.NAME] = copy.deepcopy(route.DIRECT_SERVICE)
        self.assertEqual(yaml.safe_load(direct), expected)
        self.assertIn("# preserved unrelated comment", direct)
        self.assertEqual(yaml.safe_load(direct)["http"]["routers"][route.NAME]["entryPoints"], ["https"])
        backup = self.path.with_name(".kindlesyncer-dynamic.before-direct-network.yml")
        self.assertEqual(backup.read_text(), self.legacy)
        self.assertEqual(stat.S_IMODE(backup.stat().st_mode), 0o600)
        self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), direct)
        self.run_action("rollback-direct")
        self.assertEqual(self.path.read_text(), self.legacy)

    def test_alias_required_for_mutation(self):
        self.alias_ready = False
        with self.assertRaisesRegex(RuntimeError, "unique alias"):
            self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), self.legacy)

    def test_alias_collision_rejected(self):
        self.alias_collision = True
        with self.assertRaisesRegex(RuntimeError, "another container"):
            self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), self.legacy)

    def test_install_does_not_silently_upgrade_old_upstream(self):
        with self.assertRaisesRegex(RuntimeError, "explicit migrate-direct"):
            self.run_action("install")
        self.assertEqual(self.path.read_text(), self.legacy)

    def test_public_entrypoint_refused(self):
        self.fragment["http"]["routers"][route.NAME]["entryPoints"] = ["external-https"]
        (self.root / "traefik-local.yaml").write_text(yaml.safe_dump(self.fragment))
        with self.assertRaisesRegex(RuntimeError, "local HTTPS only"):
            self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), self.legacy)

    def test_unexpected_owned_service_is_not_overwritten(self):
        changed = self.legacy.replace("http://172.18.0.1:18081", "http://192.0.2.10:9999")
        self.path.write_text(changed)
        with self.assertRaisesRegex(RuntimeError, "unexpected existing route"):
            self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), changed)

    def test_direct_route_removal_leaves_unrelated_bytes(self):
        self.run_action("migrate-direct")
        self.run_action("remove")
        self.assertEqual(self.path.read_text(), self.original)

    def test_concurrent_change_is_preserved_not_replaced(self):
        original_backup = route.private_backup
        changed = self.legacy + "# concurrent owner edit\n"
        def create_then_change(*args):
            original_backup(*args)
            self.path.write_text(changed)
        with patch.object(route, "private_backup", create_then_change):
            with self.assertRaisesRegex(RuntimeError, "changed concurrently"):
                self.run_action("migrate-direct")
        self.assertEqual(self.path.read_text(), changed)


if __name__ == "__main__":
    unittest.main()
