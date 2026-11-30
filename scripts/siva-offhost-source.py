"""Stream one SIVA backup artifact over the invoking SSH connection."""

from contextlib import ExitStack
import hashlib
import io
import json
import os
from pathlib import Path
import re
import stat
import sys
import tarfile
import time


APP = Path("/opt/studenthub")
SOURCE_HOST = "92.38.49.236"
DAILY_NAME = re.compile(r"studenthub-(\d{4}-\d{2}-\d{2})\.dump|uploads-(\d{4}-\d{2}-\d{2})\.tgz")
RELEASE_MARKER = re.compile(r"[0-9a-f]{12,40}")
CONFIG_FILES = (".env", "wabot.env", "kaspi-pos.env")
REQUIRED_CONFIG_FILES = (".env", "wabot.env")
MAX_AGE = 24 * 60 * 60


def latest_pair(names):
    dates = [match.group(1) or match.group(2) for name in names if (match := DAILY_NAME.fullmatch(name))]
    if not dates:
        raise ValueError("SIVA daily backup files were unavailable")
    day = max(dates)
    pair = (f"studenthub-{day}.dump", f"uploads-{day}.tgz")
    if any(name not in names for name in pair):
        raise ValueError("newest SIVA daily backup pair was incomplete")
    return day, pair


def snapshot_file(stack, directory, name, owner):
    descriptor = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
    stream = stack.enter_context(os.fdopen(descriptor, "rb"))
    info = os.fstat(descriptor)
    if (not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600
            or (info.st_uid, info.st_gid) != owner or info.st_nlink != 1 or info.st_size <= 0):
        raise ValueError(f"unexpected ownership, mode, type, or size for {name}")
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
    stream.seek(0)
    return stream, info, {"bytes": info.st_size, "mtime": int(info.st_mtime), "sha256": digest.hexdigest()}


def add_member(archive, name, stream, size, mtime):
    member = tarfile.TarInfo(name)
    member.size, member.mtime, member.mode = size, mtime, 0o600
    archive.addfile(member, stream)


def read_release(path, owner):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(descriptor, "rb") as marker:
        info = os.fstat(descriptor)
        if not stat.S_ISREG(info.st_mode) or (info.st_uid, info.st_gid) != owner or info.st_size > 128:
            raise ValueError("SIVA deployed release marker permissions or size were unexpected")
        release = marker.read(128).removesuffix(b"\n").decode("ascii")
    if not RELEASE_MARKER.fullmatch(release):
        raise ValueError("SIVA deployed release marker was invalid")
    return release


def main(kind, snapshot_id, app=APP, owner=(0, 0)):
    if app.resolve() != app:
        raise ValueError("SIVA application directory was a symbolic link")
    with ExitStack() as stack:
        root = app / "backups" if kind == "data" else app
        directory = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        stack.callback(os.close, directory)
        info = os.fstat(directory)
        if (info.st_uid, info.st_gid) != owner or (kind == "data" and stat.S_IMODE(info.st_mode) != 0o700):
            raise ValueError("SIVA source directory permissions were unexpected")

        now = int(time.time())
        release_marker = app / "docker/DEPLOYED_SHA"
        release = read_release(release_marker, owner)
        manifest = {
            "format": "siva-offhost-v1",
            "kind": kind,
            "source_host": SOURCE_HOST,
            "snapshot_id": snapshot_id,
            "checked_at": now,
            "observed_deployed_sha": release,
        }
        listed = set(os.listdir(directory))
        if kind == "data":
            day, names = latest_pair(listed)
            manifest["backup_date"] = day
        else:
            for name in REQUIRED_CONFIG_FILES:
                if name not in listed:
                    raise ValueError(f"required SIVA configuration {name} was missing")
            names = [name for name in CONFIG_FILES if name in listed]
            manifest["missing"] = [name for name in CONFIG_FILES if name not in listed]

        members = {name: snapshot_file(stack, directory, name, owner) for name in names}
        if kind == "data":
            if any(not -300 <= now - item[1].st_mtime < MAX_AGE for item in members.values()):
                raise ValueError("daily backup member was outside the freshness window")
            if members[names[0]][1].st_mtime_ns > members[names[1]][1].st_mtime_ns:
                raise ValueError("daily dump was newer than its uploads archive")
        manifest["files"] = {name: item[2] for name, item in members.items()}
        manifest_bytes = json.dumps(manifest, sort_keys=True).encode("ascii")

        with tarfile.open(fileobj=sys.stdout.buffer, mode="w|", format=tarfile.USTAR_FORMAT) as archive:
            add_member(archive, "manifest.json", io.BytesIO(manifest_bytes), len(manifest_bytes), now)
            for name, (stream, _, details) in members.items():
                add_member(archive, name, stream, details["bytes"], details["mtime"])
        sys.stdout.buffer.flush()
        for name, (_, before, _) in members.items():
            after = os.stat(name, dir_fd=directory, follow_symlinks=False)
            if (after.st_ino, after.st_dev, after.st_size, after.st_mtime_ns, after.st_ctime_ns) != (
                    before.st_ino, before.st_dev, before.st_size, before.st_mtime_ns, before.st_ctime_ns):
                raise ValueError("SIVA source changed during transfer")
        if set(manifest.get("missing", [])) & set(os.listdir(directory)):
            raise ValueError("SIVA optional config appeared during transfer")
        if read_release(release_marker, owner) != release:
            raise ValueError("SIVA deployment changed during transfer")


if __name__ == "__main__":
    try:
        if len(sys.argv) != 3 or sys.argv[1] not in ("data", "config") or not re.fullmatch(r"[0-9a-f]{32}", sys.argv[2]):
            raise ValueError("invalid SIVA artifact request")
        main(sys.argv[1], sys.argv[2])
    except (OSError, ValueError) as error:
        print(f"SIVA backup source failed: {error}", file=sys.stderr)
        sys.exit(1)
