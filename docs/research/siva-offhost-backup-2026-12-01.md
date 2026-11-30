# SIVA laptop backup · 2026-12-01

The proposed off-host destination is the operator's laptop. The backup copy is
limited to SIVA's daily database and uploads pair and a separately encrypted
snapshot of its application configuration.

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

The first production copy, recovery from that copy, and user timer activation
are pending review. The rehearsal used fake SSH, synthetic data and a temporary
GnuPG home. Actual deployment configuration, backup data and local key material
were excluded from the fixtures.

[Installation and recovery runbook](../operations/offhost-backup.md)
