# SIVA database restore rehearsal · 2026-12-01

The manual production snapshot restored into an isolated PostgreSQL 16 instance.
The exact deployed SIVA API image then applied its three pending migrations and
reached the same 78-entry ledger observed on production.

## Archive and target

| Check | Observation |
| --- | --- |
| Production source | `/root/studenthub-before-agent-20261130T194845Z.dump`, 4,776,279 bytes, mode `0600`, captured at approximately 19:48 UTC on November 30. |
| Transfer integrity | Source and private temporary copy matched SHA-256 `18d02ad792c1b8bc6f2bab7074fd34a2205ecfde2e389466a40df95c928ff357`. |
| Archive identity | Custom format, database `studenthub`, source PostgreSQL and `pg_dump` 16.16, 206 public table-data entries. |
| Local target | `postgres:16-alpine` at 16.13, new `siva_night_restore_verify` database, tmpfs data, no published ports or network access outside the sandbox. PostgreSQL was capped at 1 CPU and 512 MiB. |
| Release artifact | `studenthub-api:33a586109904`. The local and active production image IDs both matched `sha256:84c747d04975e627bed454a28f96b0537c25dc9ac9b224a8ed275ee06170d3c8`. |

## Database verification

1. Provisioned the cluster-level `app_user NOLOGIN` role and granted it to the
   original database owner `studenthub`. Ran `pg_restore --exit-on-error
   --single-transaction`. Exit status was 0, with zero error or warning lines
   in the restore log. Restore time was approximately 4 seconds.
2. All 206 public table names matched the archive catalog. PostgreSQL reported
   1,277 validated constraints, 539 valid indexes, 205 RLS-enabled tables, and
   238 policy definitions. Aggregate reads succeeded on `users`, `reminders`,
   and `revoked_sessions`.
3. The archive's 75 migration names were present in the shipped image. The image's
   `/app/migrate` applied `20261205000900_wa_agent.sql`,
   `20261205001000_wa_training.sql`, and
   `20261205001100_retire_feedback_staff_grants.sql`. The resulting ledger
   matched all 78 shipped migration names exactly. A separate production read-only
   query found the release already at 78 with those same three names.
4. After migrating, a transaction inserted two synthetic owners and revoked
   sessions. Under `app_user` and one synthetic owner context, the restored RLS
   policy returned the matching synthetic session alone. The restored foreign key
   rejected a synthetic session with a missing owner. The transaction rolled back.
5. Transfer, container startup, restore, migration and assertions took about
   10 seconds on the rehearsal host. The scratch PostgreSQL container, tmpfs
   database, private dump and temporary logs were removed and their absence
   verified. The report retains metadata and aggregate verification results.

## Scheduled backups and production permissions

- The root cron on `92.38.49.236` runs `/root/backup-studenthub.sh` at 03:40
  VPS time (UTC+05:00). There were 11 scheduled custom-format dumps and 11
  upload archives in `/opt/studenthub/backups`. The latest scheduled dump,
  from November 30 at 03:40, was 3,963,258 bytes and had 203 public table-data
  entries in its catalog. Its paired upload archive contained four directories
  and zero regular files, matching the regular file count in the mounted uploads
  tree at the time of the check.
- The backup directory was root-owned with mode `0755` and 26 root-owned SIVA
  backup files were `0644`. All four older manually named dumps identified
  themselves as `studenthub` in their catalogs. The root cron is the scheduled
  writer. Running SIVA containers have no mounts of the backup directory or its
  parent. The directory was changed to `0700` and all 26 confirmed regular,
  single-link SIVA files to `0600`. Metadata rechecks verified mode and
  ownership, and the production API remained healthy with HTTP 200.
- The checked-in [backup script](../../docker/backup-studenthub.sh) sets
  `umask 077`, enforces the directory mode and stages complete files before
  publishing them. Before replacing the live script, the installer matched its
  active operations to the staged custom dump, uploads archive, and local
  `-mtime +14` retention. At 20:37:29 UTC on November 30 (01:37:29 VPS time on
  December 1), the reviewed script was installed atomically as root:root with
  mode `0700`. The installed SHA-256 matched commit `3885693b` at
  `953d413639f95e5596c4b8a021e8ec538ead5b1ebf3a66010ea8c69d17d8e0ea`.
  The previous script was preserved with mode `0600` at
  `/root/backup-studenthub.sh.before-20261130T203729Z` and matched SHA-256
  `6d8a40a5a7271299112f0dc8089e07c5edbd746980c62cae21849e1df380ceda`.
  The installed script passed `sh -n`, the root crontab hash was unchanged, and
  the production API returned HTTP 200. Verification of the first scheduled
  backup under the updated script remains pending.

## Recovery coverage

The full database restore covered the manual archive. The scheduled archive was
checked at the catalog level. The rehearsal exercised PostgreSQL and the release
migration binary. Application recovery, file retrieval, production cutover and
disaster recovery timings remain unverified. The database snapshot and scheduled
archive on the VPS share the production host's failure domain.

Production's SIVA cron script showed local dump, uploads archive and retention
operations. The inspected root cron and backup tool configuration locations
provided no SIVA off-host destination to query. Off-host copies, recovery of
secrets, the mounted library, the WhatsApp session volume, the optional Kaspi POS
data volume and upload recovery remain unverified.

[Current backup and recovery runbook](../operations/backup-restore.md) ·
[Previous operations audit](site-audit-2026-11-30/backend-operations.md)
