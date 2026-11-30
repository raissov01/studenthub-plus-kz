# SIVA laptop backup · 2026-12-01

The operator's laptop holds an authenticated SIVA database and uploads copy
and a separately encrypted snapshot of its application configuration.

The transfer uses the existing VPS SSH identity with strict host key checking.
The backup streams directly into two AES-256/OCB GnuPG files in private staging
storage. Authentication and member checksum verification finish before the
bundle is published. The data and configuration manifests share a snapshot
identifier and the observed SIVA release SHA. The optional user timer has no
production scheduling dependency beyond the existing 03:40 VPS cron.

The VPS metadata check confirmed Python 3.12.3 and root-owned mode `0600`
application and WhatsApp configuration files. The optional Kaspi POS application
configuration path was absent. The check read file metadata only. GnuPG 2.4.4 on
the laptop emitted AES-256/OCB packets and rejected a tampered synthetic stream.

Nine fixtures passed with fake SSH and real local GnuPG. They checked both
archives and their modes, required API and WhatsApp configuration, explicit
absence of optional Kaspi configuration, SSH failure after a complete stream,
GnuPG failure, an out-of-space error, and stale or incomplete source pairs.
The local verifier accepted genuine AES-256/OCB and rejected truncated
ciphertext, an unencrypted `gpg --store` packet, AES-128/OCB, and AES-256/MDC.
The verifier reads GnuPG's machine status on a separate descriptor and
requires the expected mode and completed authentication before accepting a
bundle.

The fixtures also checked daily retention, interruption after retiring an
older bundle, the shared recovery lock, and refusal to replace a missing
passphrase when published bundles exist. The user service and persistent timer
passed `systemd-analyze --user verify` against a temporary executable path.
The service allows four starts per activation window, with five minutes before
each retry.

The fixtures used fake SSH, synthetic data and a temporary GnuPG home.
The 12–40 character Git revision format has a separate fixture covering valid
12, 13 and 40 character markers and rejecting malformed inputs.

## First production copy

The first supervised user-service attempt at 21:30 UTC reached the VPS and
rejected its legitimate 12-character deploy tag. It published no bundle.
The deploy script intentionally uses `git rev-parse --short=12`, which can
return a longer unique prefix. Commit `ee115680` updated both validators to
accept only lowercase hexadecimal markers with 12 to 40 characters. The
corrected source accepted the existing VPS marker.

The reviewed scripts were installed in the dedicated laptop directory. The
same user service finished successfully at 21:35:12 UTC on November 30. A
separate invocation authenticated and checked both encrypted artifacts.

| Check | Observation |
| --- | --- |
| Daily source pair | `studenthub-2026-11-30.dump` (3,963,258 bytes) and `uploads-2026-11-30.tgz` (204 bytes). Both are from 03:40 VPS time on November 30, or 22:40 UTC on November 29. |
| Observed release at capture | `33a586109904` at 21:35 UTC on November 30, about 23 hours after the daily snapshot. |
| Encrypted laptop bundle | `siva-2026-11-30-20261130T213512092960Z.backup` (3,984,133 bytes across its two encrypted artifacts). |
| Configuration coverage | `.env` and `wabot.env` authenticated with the matched data snapshot identifier. `kaspi-pos.env` was explicitly marked absent. |
| Local permissions | Dedicated state, GnuPG home and bundle directories `0700`. Passphrase and both encrypted artifacts `0600`. |
| User timer | Enabled and active after the manual service succeeded. First scheduled trigger November 30 at 23:10 UTC, or December 1 at 04:10 VPS time. Persistent timer, with failure retries at five-minute intervals and at most four starts in three hours. |

## Recovery rehearsal from the laptop bundle

1. Reverified both artifacts under the shared backup lock. Streamed the
   authenticated PostgreSQL 16.16 custom dump from the data ciphertext into
   an isolated PostgreSQL 16.13 container with tmpfs storage, no external
   network access, a one-CPU cap and a 512 MiB memory cap. The restore exited
   successfully in about four seconds with zero error or warning lines.
2. All 203 public table names matched the archive's table-data catalog.
   PostgreSQL reported 1,269 validated constraints, 535 valid indexes, 202
   row-level security tables and 236 policies. Aggregate reads succeeded on
   `users`, `reminders` and `revoked_sessions`.
3. The backup started at 71 migration entries. The deployed API image
   `studenthub-api:33a586109904` applied seven migrations and matched its
   78 shipped names exactly. The local image ID matched the active production
   image, `sha256:84c747d04975e627bed454a28f96b0537c25dc9ac9b224a8ed275ee06170d3c8`.
4. A separate migration pass used the same runner with a read-only migration
   directory from detached commit `e705664b59c660b606bc43d59c82fcb81191c928`.
   It applied migrations 012 through 017 and matched all 84 names from that
   commit. A transaction using synthetic rows exercised session policy
   isolation and the session owner foreign key, then rolled back.
5. The recovered uploads archive listed four directories and zero files.
   Verification and the database rehearsal took about nine seconds before
   teardown. The decrypted dump streamed directly to PostgreSQL. The scratch
   container, tmpfs database and private logs were removed.

The manual user service and the encrypted database recovery are verified.
The first scheduled timer invocation, application cutover, application
decryption with the captured configuration, library files, WhatsApp linked
device state, and Kaspi POS volume recovery remain unverified. The observed
release marker and configuration describe the capture time. They may differ
from the software and keys in service when an older daily database was dumped.

[Installation and recovery runbook](../operations/offhost-backup.md)
