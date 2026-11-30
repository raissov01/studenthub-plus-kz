"""SIVA's encrypted backup fixtures. All SSH and backup content is synthetic."""

from datetime import datetime, timedelta
import errno
import hashlib
import importlib.util
import os
from pathlib import Path
import shutil
import stat
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("siva_offhost", Path(__file__).with_name("siva-offhost-backup.py"))
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)

FAKE_SSH = """#!/usr/bin/env python3
import os
from pathlib import Path
import sys

host, command, stdin, kind, snapshot_id = sys.argv[-5:]
assert (host, command, stdin) == ("root@92.38.49.236", "python3", "-")
scope = {"__name__": "siva_fake_ssh"}
exec(compile(sys.stdin.buffer.read(), "<siva-ssh-fixture>", "exec"), scope)
try:
    scope["main"](kind, snapshot_id, Path(os.environ["SIVA_TEST_SOURCE"]), (os.getuid(), os.getgid()))
except (OSError, ValueError):
    sys.exit(7)
if os.environ.get("SIVA_TEST_FAIL_SSH") == kind:
    sys.exit(23)
"""


def private_write(path, data):
    path.write_bytes(data)
    path.chmod(0o600)


class OffhostBackupTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory(prefix="siva-test-")
        self.addCleanup(scratch.cleanup)
        root = Path(scratch.name)
        self.state = root / "state"
        self.source = root / "app"
        self.source.mkdir(mode=0o700)
        (self.source / "docker").mkdir()
        (self.source / "docker/DEPLOYED_SHA").write_text("a" * 40 + "\n")
        source_backups = self.source / "backups"
        source_backups.mkdir(mode=0o700)
        mtime = int(time.time()) - 60
        self.day = datetime.fromtimestamp(mtime, backup.VPS_TIMEZONE).date()
        self.dump = source_backups / f"studenthub-{self.day}.dump"
        self.upload = source_backups / f"uploads-{self.day}.tgz"
        for path, data in ((self.dump, b"synthetic database bytes"), (self.upload, b"synthetic upload bytes")):
            private_write(path, data)
            os.utime(path, (mtime, mtime))

        private_write(self.source / ".env", b"SYNTHETIC_CONFIG_VALUE=fixture-secret\n")
        private_write(self.source / "wabot.env", b"SYNTHETIC_BOT=fixture-bot\n")
        private_write(self.source / "other-project.env", b"must never be copied")
        private_write(source_backups / "before-change.dump", b"must never be copied")

        bins = root / "bin"
        bins.mkdir()
        (bins / "ssh").write_text(FAKE_SSH)
        (bins / "ssh").chmod(0o700)
        actual_gpg = shutil.which("gpg")
        self.assertIsNotNone(actual_gpg)
        (bins / "gpg").write_text(f"""#!/bin/sh
if [ "${{SIVA_TEST_FAIL_GPG:-0}}" = 1 ]; then exit 9; fi
exec '{actual_gpg}' "$@"
""")
        (bins / "gpg").chmod(0o700)
        environment = patch.dict(os.environ, {
            "PATH": f"{bins}:{os.environ['PATH']}", "SIVA_TEST_SOURCE": str(self.source),
        })
        environment.start()
        self.addCleanup(environment.stop)

        backup.init_state(self.state)
        self.addCleanup(subprocess.run, ["gpgconf", "--homedir", str(self.state / "gnupg"),
                                         "--kill", "gpg-agent"], check=True)

    def bundle_names(self):
        return sorted(path.name for path in self.state.iterdir() if backup.BUNDLE_NAME.fullmatch(path.name))

    def test_round_trip_metadata_modes_and_tamper_rejection(self):
        with (self.state / "passphrase").open("rb") as key:
            original_key_digest = hashlib.file_digest(key, "sha256").digest()
        backup.init_state(self.state)
        with (self.state / "passphrase").open("rb") as key:
            self.assertEqual(hashlib.file_digest(key, "sha256").digest(), original_key_digest)
        bundle, data, config = backup.copy_latest(self.state)
        self.assertEqual(stat.S_IMODE(bundle.stat().st_mode), 0o700)
        self.assertEqual(data["backup_date"], str(self.day))
        self.assertEqual(data["observed_deployed_sha"], "a" * 40)
        self.assertEqual(set(data["files"]), {self.dump.name, self.upload.name})
        self.assertEqual(set(config["files"]), {".env", "wabot.env"})
        self.assertEqual(config["missing"], ["kaspi-pos.env"])
        self.assertEqual(data["snapshot_id"], config["snapshot_id"])
        for artifact in bundle.iterdir():
            self.assertEqual(stat.S_IMODE(artifact.stat().st_mode), 0o600)
            self.assertNotIn(b"fixture-secret", artifact.read_bytes())
        command = backup.gpg_command(self.state)
        self.assertEqual(backup.verify_bundle(bundle, command), (data, config))
        path = bundle / "config.tar.gpg"
        path.write_bytes(path.read_bytes()[:-12])
        with self.assertRaises((backup.BackupError, backup.tarfile.TarError)):
            backup.verify_bundle(bundle, command)

    def test_ssh_error_after_successful_stream_never_publishes(self):
        previous, _, _ = backup.copy_latest(self.state)
        with patch.dict(os.environ, {"SIVA_TEST_FAIL_SSH": "config"}), self.assertRaises(backup.BackupError):
            backup.copy_latest(self.state)
        self.assertEqual(self.bundle_names(), [previous.name])
        self.assertFalse(list(self.state.glob(".copy-*")))

    def test_crypto_and_disk_failures_never_publish(self):
        with patch.dict(os.environ, {"SIVA_TEST_FAIL_GPG": "1"}), self.assertRaises(backup.BackupError):
            backup.copy_latest(self.state)
        real_fsync = os.fsync

        def full_disk(descriptor):
            if os.readlink(f"/proc/self/fd/{descriptor}").endswith("config.tar.gpg"):
                raise OSError(errno.ENOSPC, "synthetic disk full")
            return real_fsync(descriptor)

        with patch.object(backup.os, "fsync", full_disk), self.assertRaises(OSError):
            backup.copy_latest(self.state)
        self.assertFalse(self.bundle_names())
        self.assertFalse(list(self.state.glob(".copy-*")))

    def test_stale_or_incomplete_pair_and_missing_primary_config_fail(self):
        stale = int(time.time()) - 25 * 60 * 60
        with self.subTest("stale"):
            os.utime(self.dump, (stale, stale))
            with self.assertRaises(backup.BackupError):
                backup.copy_latest(self.state)
            recent = int(time.time()) - 120
            os.utime(self.dump, (recent, recent))
        with self.subTest("incomplete"):
            previous = self.upload.read_bytes()
            self.upload.unlink()
            with self.assertRaises(backup.BackupError):
                backup.copy_latest(self.state)
            private_write(self.upload, previous)
        with self.subTest("primary configuration missing"):
            (self.source / ".env").unlink()
            with self.assertRaises(backup.BackupError):
                backup.copy_latest(self.state)
        self.assertFalse(self.bundle_names())
        self.assertFalse(list(self.state.glob(".copy-*")))

    def test_retention_keeps_latest_per_day_and_preserves_unrelated_paths(self):
        for offset in range(1, 16):
            day = self.day - timedelta(days=offset)
            bundle = self.state / f"siva-{day}-20260101T000000000000Z.backup"
            bundle.mkdir(mode=0o700)
            for kind in backup.ARTIFACTS:
                private_write(bundle / f"{kind}.tar.gpg", b"synthetic retention fixture")
        unrelated = self.state / "unrelated.backup"
        unrelated.mkdir()
        previous, _, _ = backup.copy_latest(self.state)
        newest, _, _ = backup.copy_latest(self.state)
        self.assertNotEqual(previous, newest)
        self.assertFalse(previous.exists())
        self.assertTrue(newest.exists())
        self.assertTrue(unrelated.exists())
        self.assertEqual(len(self.bundle_names()), backup.RETAIN)


if __name__ == "__main__":
    unittest.main()
