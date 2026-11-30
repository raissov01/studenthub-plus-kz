#!/usr/bin/env python3
"""Copy and verify SIVA's nightly backup on the operator's laptop."""

import argparse
from contextlib import contextmanager
from datetime import date, datetime, timedelta, timezone
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import signal
import stat
import subprocess
import sys
import tarfile
import tempfile
from threading import Thread
import time


STATE = Path.home() / ".local/share/siva-offhost-backup"
SOURCE = "root@92.38.49.236"
CONFIG_FILES = (".env", "wabot.env", "kaspi-pos.env")
REQUIRED_CONFIG_FILES = {".env", "wabot.env"}
ARTIFACTS = ("data", "config")
RETAIN = 14
MAX_AGE = 24 * 60 * 60
VPS_TIMEZONE = timezone(timedelta(hours=5))
BUNDLE_NAME = re.compile(r"siva-(\d{4}-\d{2}-\d{2})-\d{8}T\d{12}Z\.backup")
RELEASE_MARKER = re.compile(r"[0-9a-f]{12,40}")
RETIRED_PREFIX = ".retired-"
EXPECTED_DECRYPTION = (
    b"BEGIN_DECRYPTION", b"DECRYPTION_INFO 0 9 2", b"DECRYPTION_OKAY", b"END_DECRYPTION",
)
DECRYPTION_EVENTS = {
    b"BEGIN_DECRYPTION", b"DECRYPTION_INFO", b"DECRYPTION_OKAY", b"END_DECRYPTION",
    b"DECRYPTION_FAILED", b"BADMDC",
}


class BackupError(Exception):
    pass


def require_private(path, directory=False):
    info = path.lstat()
    expected = 0o700 if directory else 0o600
    correct_type = stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode)
    if (not correct_type or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != expected
            or (not directory and info.st_nlink != 1)):
        raise BackupError(f"unexpected owner, mode, or type for {path}")


@contextmanager
def backup_lock(state, shared=False):
    require_private(state, directory=True)
    path = state / "copy.lock"
    descriptor = os.open(path, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    with os.fdopen(descriptor, "r+") as lock:
        require_private(path)
        try:
            fcntl.flock(lock, fcntl.LOCK_SH if shared else fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as error:
            raise BackupError("SIVA backup storage is busy") from error
        yield


def init_state(state):
    state.mkdir(mode=0o700, parents=True, exist_ok=True)
    with backup_lock(state):
        home = state / "gnupg"
        home.mkdir(mode=0o700, exist_ok=True)
        require_private(home, directory=True)
        key = state / "passphrase"
        if key.exists() or key.is_symlink():
            require_private(key)
            if key.stat().st_size != 65:
                raise BackupError("SIVA encryption passphrase file has an unexpected size")
            return
        if any(BUNDLE_NAME.fullmatch(path.name) for path in state.iterdir()):
            raise BackupError("restore the original SIVA passphrase before using existing bundles")
        descriptor = os.open(key, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(descriptor, "w", encoding="ascii") as secret:
            secret.write(secrets.token_hex(32) + "\n")
            secret.flush()
            os.fsync(secret.fileno())
        sync_directory(state)


def gpg_command(state):
    require_private(state, directory=True)
    require_private(state / "gnupg", directory=True)
    require_private(state / "passphrase")
    if (state / "passphrase").stat().st_size != 65:
        raise BackupError("SIVA encryption passphrase file has an unexpected size")
    return [
        "gpg", "--homedir", str(state / "gnupg"), "--no-options", "--batch", "--no-tty",
        "--pinentry-mode", "loopback", "--no-symkey-cache",
        "--passphrase-file", str(state / "passphrase"),
    ]


@contextmanager
def child(command, **options):
    process = subprocess.Popen(command, **options)
    try:
        yield process
    finally:
        if process.poll() is None:
            process.kill()
        process.wait()
        for pipe in (process.stdin, process.stdout):
            if pipe is not None:
                pipe.close()


def validate_manifest(manifest, kind, fresh):
    if (not isinstance(manifest, dict) or manifest.get("format") != "siva-offhost-v1"
            or manifest.get("kind") != kind or manifest.get("source_host") != SOURCE.split("@")[1]):
        raise BackupError("unsupported SIVA backup manifest")
    snapshot_id = manifest.get("snapshot_id", "")
    if not isinstance(snapshot_id, str) or not re.fullmatch(r"[0-9a-f]{32}", snapshot_id):
        raise BackupError("invalid SIVA snapshot identifier")
    released = manifest.get("observed_deployed_sha", "")
    if not isinstance(released, str) or not RELEASE_MARKER.fullmatch(released):
        raise BackupError("invalid SIVA release marker")
    files = manifest.get("files")
    checked = manifest.get("checked_at")
    if not isinstance(files, dict) or type(checked) is not int:
        raise BackupError("invalid SIVA backup files or check time")

    if kind == "data":
        day = manifest.get("backup_date", "")
        if not isinstance(day, str) or date.fromisoformat(day).isoformat() != day:
            raise BackupError("invalid SIVA backup date")
        names = (f"studenthub-{day}.dump", f"uploads-{day}.tgz")
        if set(files) != set(names):
            raise BackupError("invalid SIVA daily backup pair")
    else:
        names = tuple(name for name in CONFIG_FILES if name in files)
        missing = [name for name in CONFIG_FILES if name not in files]
        if (not REQUIRED_CONFIG_FILES.issubset(names) or set(files) != set(names)
                or manifest.get("missing") != missing):
            raise BackupError("invalid SIVA config allowlist or missing-file metadata")

    now = int(time.time())
    if fresh and not -300 <= now - checked < MAX_AGE:
        raise BackupError("SIVA source check time is outside the freshness window")
    for name in names:
        details = files[name]
        if not isinstance(details, dict):
            raise BackupError("invalid SIVA backup file metadata")
        size, mtime, digest = (details.get(field) for field in ("bytes", "mtime", "sha256"))
        if (type(size) is not int or size <= 0 or type(mtime) is not int
                or mtime > checked + 300
                or not isinstance(digest, str) or not re.fullmatch(r"[0-9a-f]{64}", digest)):
            raise BackupError("invalid SIVA backup size, timestamp, or digest")
        if kind == "data":
            if datetime.fromtimestamp(mtime, VPS_TIMEZONE).date().isoformat() != day:
                raise BackupError("SIVA backup member date does not match the manifest")
            if checked - mtime >= MAX_AGE or (fresh and now - mtime >= MAX_AGE):
                raise BackupError("SIVA daily backup member is outside the freshness window")
    return names


def require_member(archive, name):
    member = archive.next()
    if member is None or member.name != name or not member.isreg():
        raise BackupError(f"archive is missing the expected regular member {name}")
    return member


def read_manifest(plaintext, kind, fresh):
    with tarfile.open(fileobj=plaintext, mode="r|") as archive:
        member = require_member(archive, "manifest.json")
        if not 0 < member.size <= 8192:
            raise BackupError("invalid SIVA backup manifest size")
        with archive.extractfile(member) as manifest_file:
            manifest = json.loads(manifest_file.read())
        for name in validate_manifest(manifest, kind, fresh):
            meta = manifest["files"][name]
            member = require_member(archive, name)
            if member.size != meta["bytes"] or member.mtime != meta["mtime"]:
                raise BackupError("SIVA archive member metadata mismatch")
            digest = hashlib.sha256()
            with archive.extractfile(member) as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
            if digest.hexdigest() != meta["sha256"]:
                raise BackupError("SIVA archive member checksum mismatch")
        if archive.next() is not None:
            raise BackupError("SIVA archive contains an unexpected member")
    while plaintext.read(1024 * 1024):
        pass
    return manifest


def read_decryption_status(status_pipe, events):
    prefix = b"[GNUPG:] "
    try:
        for line in status_pipe:
            if not line.startswith(prefix):
                continue
            event = line[len(prefix):].rstrip(b"\r\n")
            name = event.partition(b" ")[0]
            if name in DECRYPTION_EVENTS and len(events) <= len(EXPECTED_DECRYPTION):
                events.append(event if name == b"DECRYPTION_INFO" else name)
    except OSError:
        events.append(b"STATUS_READ_FAILED")


def verify_archive(path, command, kind, fresh):
    require_private(path)
    read_fd, write_fd = os.pipe()
    events = []
    with os.fdopen(read_fd, "rb") as status_pipe, os.fdopen(write_fd, "wb") as child_status:
        monitor = Thread(target=read_decryption_status, args=(status_pipe, events), daemon=True)
        monitor.start()
        try:
            decrypt_command = command + ["--status-fd", str(write_fd), "--decrypt", str(path)]
            with child(decrypt_command, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                       pass_fds=(write_fd,)) as decrypt:
                child_status.close()
                manifest = read_manifest(decrypt.stdout, kind, fresh)
                exit_status = decrypt.wait()
        finally:
            child_status.close()
            monitor.join()
    if exit_status != 0 or tuple(events) != EXPECTED_DECRYPTION:
        raise BackupError("GnuPG did not authenticate an AES-256/OCB SIVA artifact")
    return manifest


def verify_bundle(bundle, command, fresh=False):
    require_private(bundle, directory=True)
    expected = {f"{kind}.tar.gpg" for kind in ARTIFACTS}
    if {path.name for path in bundle.iterdir()} != expected:
        raise BackupError("SIVA bundle must contain its two encrypted artifacts")
    data, config = (
        verify_archive(bundle / f"{kind}.tar.gpg", command, kind, fresh) for kind in ARTIFACTS
    )
    if data["snapshot_id"] != config["snapshot_id"] or data["observed_deployed_sha"] != config["observed_deployed_sha"]:
        raise BackupError("SIVA data and config artifacts belong to different snapshots or releases")
    return data, config


def run_transfer(source_program, ciphertext, command, kind, snapshot_id):
    ssh_command = [
        "ssh", "-T", "-x", "-a", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
        "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=15",
        "-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=3",
        SOURCE, "python3", "-", kind, snapshot_id,
    ]
    encrypt_command = command + [
        "--cipher-algo", "AES256", "--compress-algo", "none", "--force-aead",
        "--aead-algo", "OCB", "--symmetric", "--output", "-",
    ]
    with child(ssh_command, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as ssh:
        with child(encrypt_command, stdin=ssh.stdout, stdout=ciphertext, stderr=subprocess.DEVNULL) as encrypt:
            ssh.stdout.close()
            ssh.stdin.write(source_program)
            ssh.stdin.close()
            if encrypt.wait() != 0:
                raise BackupError("GnuPG encryption or ciphertext write failed")
        if ssh.wait() != 0:
            raise BackupError("SIVA SSH transfer or source check failed")


def sync_directory(state):
    descriptor = os.open(state, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def prune_archives(state):
    kept_dates = set()
    for bundle in sorted(state.iterdir(), reverse=True):
        match = BUNDLE_NAME.fullmatch(bundle.name)
        if not match:
            continue
        day = match.group(1)
        if day not in kept_dates and len(kept_dates) < RETAIN:
            kept_dates.add(day)
            continue
        require_private(bundle, directory=True)
        encrypted_files = {bundle / f"{kind}.tar.gpg" for kind in ARTIFACTS}
        if set(bundle.iterdir()) != encrypted_files:
            raise BackupError(f"unexpected contents in SIVA retention candidate {bundle.name}")
        for path in encrypted_files:
            require_private(path)
        bundle.rename(state / f"{RETIRED_PREFIX}{bundle.name}")
    sync_directory(state)

    for retired in state.iterdir():
        if not retired.name.startswith(RETIRED_PREFIX) or not BUNDLE_NAME.fullmatch(retired.name[len(RETIRED_PREFIX):]):
            continue
        require_private(retired, directory=True)
        remaining = set(retired.iterdir())
        if not remaining.issubset({retired / f"{kind}.tar.gpg" for kind in ARTIFACTS}):
            raise BackupError(f"unexpected contents in retired SIVA bundle {retired.name}")
        for path in remaining:
            require_private(path)
        for path in remaining:
            path.unlink()
        retired.rmdir()


def copy_latest(state):
    with backup_lock(state):
        command = gpg_command(state)
        source_program = Path(__file__).with_name("siva-offhost-source.py").read_bytes()
        snapshot_id = secrets.token_hex(16)
        with tempfile.TemporaryDirectory(dir=state, prefix=".copy-") as staging:
            stage = Path(staging)
            for kind in ARTIFACTS:
                descriptor = os.open(stage / f"{kind}.tar.gpg", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
                with os.fdopen(descriptor, "wb") as ciphertext:
                    run_transfer(source_program, ciphertext, command, kind, snapshot_id)
                    ciphertext.flush()
                    os.fsync(ciphertext.fileno())
            data, config = verify_bundle(stage, command, fresh=True)
            if data["snapshot_id"] != snapshot_id:
                raise BackupError("SIVA source returned a different snapshot identifier")
            timestamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
            target = state / f"siva-{data['backup_date']}-{timestamp}.backup"
            sync_directory(stage)
            stage.rename(target)
            sync_directory(state)
            prune_archives(state)
            sync_directory(state)
            return target, data, config


def stop_on_signal(_signum, _frame):
    raise KeyboardInterrupt


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, stop_on_signal)
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="action", required=True)
    subcommands.add_parser("init", help="initialize the private SIVA state and passphrase")
    subcommands.add_parser("copy", help="download, authenticate, and publish the current encrypted pair")
    verify = subcommands.add_parser("verify", help="authenticate an existing bundle and display recovery metadata")
    verify.add_argument("bundle", type=Path)
    args = parser.parse_args()
    try:
        if args.action == "init":
            init_state(STATE)
            print(f"Private SIVA backup storage ready at {STATE}")
        elif args.action == "verify":
            with backup_lock(STATE, shared=True):
                data, config = verify_bundle(args.bundle, gpg_command(STATE))
            print(json.dumps({
                "data": data,
                "config": {"checked_at": config["checked_at"], "present": sorted(config["files"]),
                           "missing": config["missing"]},
            }, indent=2, sort_keys=True))
        else:
            bundle, data, config = copy_latest(STATE)
            size = sum(path.stat().st_size for path in bundle.iterdir())
            print(f"Verified SIVA encrypted copy {bundle.name} ({size} bytes, "
                  f"observed release {data['observed_deployed_sha'][:12]}, "
                  f"{len(config['missing'])} optional config files missing)")
    except (BackupError, OSError, ValueError, OverflowError, tarfile.TarError) as error:
        print(f"SIVA off-host backup failed: {error}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("SIVA off-host backup interrupted", file=sys.stderr)
        return 130
    return 0


if __name__ == "__main__":
    sys.exit(main())
