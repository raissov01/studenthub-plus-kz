# Encrypted SIVA backup on the operator laptop

The laptop can retain a recovery copy independent of the SIVA VPS. The backup
program reads the latest completed daily SIVA dump and upload archive over the
existing root SSH connection to `92.38.49.236`. It also captures the SIVA
application configuration in a separately encrypted archive so that database
decryption keys remain available after loss of the VPS.

## Contents and storage

| Artifact | Contents |
| --- | --- |
| `data.tar.gpg` | The newest `studenthub-YYYY-MM-DD.dump` and `uploads-YYYY-MM-DD.tgz` pair from `/opt/studenthub/backups`. Both files must be less than 24 hours old. |
| `config.tar.gpg` | Required `/opt/studenthub/.env` and `/opt/studenthub/wabot.env`, plus `kaspi-pos.env` when present. The manifest records the absence of the optional Kaspi configuration. |

Each artifact is a streaming GnuPG AES-256/OCB OpenPGP archive. Both encrypted
manifests carry the same snapshot identifier and the Git revision observed
during transfer. The revision contains 12 to 40 lowercase hexadecimal
characters. The manifests also record timestamps, member sizes, and SHA-256
digests for stream verification. The release marker describes the transfer
window. The database was dumped earlier by the VPS cron.

State lives in `~/.local/share/siva-offhost-backup` in a user-owned directory
with mode `0700`. Initialization creates a 256-bit random passphrase file with
mode `0600` and a dedicated GnuPG home. Keep the passphrase available alongside
the laptop's recovery copy. The copy process pipes both plaintext streams
directly from SSH to GnuPG and writes ciphertext only. A successful copy
authenticates and rehashes both archives before publishing their directory in
one rename. Verification requires GnuPG to report AES-256/OCB and complete
authentication. It retains the newest successful bundle for each of the latest 14
copied dates. When pruning an old bundle, the program first renames the entire
directory, then removes its ciphertext files. A later run can finish interrupted
cleanup. Published ciphertext files use mode `0600`.

## Installation and schedule

The prerequisites are Python 3, a GnuPG release supporting OpenPGP OCB, and
existing noninteractive SSH access with the VPS host key already trusted.
GnuPG 2.4.4 was used in rehearsal.

From a reviewed checkout, install the two scripts and initialize private
storage. Run the copy explicitly to verify that noninteractive access works.

```bash
INSTALL_DIR="$HOME/.local/libexec/siva-offhost-backup"
install -d -m 0700 "$INSTALL_DIR"
install -m 0700 scripts/siva-offhost-backup.py "$INSTALL_DIR/"
install -m 0600 scripts/siva-offhost-source.py "$INSTALL_DIR/"
"$INSTALL_DIR/siva-offhost-backup.py" init
"$INSTALL_DIR/siva-offhost-backup.py" copy
```

The optional user-level systemd timer runs daily at **23:10 UTC**, 30 minutes
after the VPS job is scheduled. `Persistent=yes` catches a missed run when the
user manager starts again. The service uses the operator's existing SSH
authentication context. An offline laptop or unavailable SSH authentication
can trigger up to three retries at five-minute intervals. A longer interruption
waits for the next daily activation or a manual copy.

```bash
install -d "$HOME/.config/systemd/user"
install -m 0644 scripts/systemd-user/siva-offhost-backup.{service,timer} "$HOME/.config/systemd/user/"
systemctl --user daemon-reload
systemctl --user enable --now siva-offhost-backup.timer
systemctl --user list-timers siva-offhost-backup.timer
journalctl --user -u siva-offhost-backup.service -n 20
```

The service reports the published bundle name, byte count, release prefix, and
number of absent optional configuration files. A failed transfer or verification
returns nonzero and preserves prior published bundles.

## Recover from the laptop

Use the laptop passphrase and a compatible GnuPG installation. Verify both
artifacts before starting recovery. This command prints the daily pair metadata
and the configuration filenames that are present or absent.
When moving the bundle to a replacement workstation, place the original
passphrase file under the private SIVA state directory with mode `0600` before
running `init`.

```bash
STATE="$HOME/.local/share/siva-offhost-backup"
INSTALL_DIR="$HOME/.local/libexec/siva-offhost-backup"
find "$STATE" -maxdepth 1 -type d -name 'siva-*.backup' -print | sort
BUNDLE="$STATE/<selected-siva-bundle>.backup"
"$INSTALL_DIR/siva-offhost-backup.py" verify "$BUNDLE"
```

For an authorized recovery, stream each decrypted artifact to a private
staging directory on the replacement host. Set `SIVA_RECOVERY_HOST` to
`root@<replacement-vps>` for a host under the operator's control and confirm
its SSH host key. Hold a shared lock
from verification through both transfers so a scheduled copy cannot prune the
selected bundle in the middle of recovery.

```bash
(
  set -euo pipefail
  exec 9<"$STATE/copy.lock"
  flock --shared 9
  "$INSTALL_DIR/siva-offhost-backup.py" verify "$BUNDLE"
  decrypt_siva() {
    gpg --homedir "$STATE/gnupg" --no-options --batch --no-tty \
      --pinentry-mode loopback --no-symkey-cache --passphrase-file "$STATE/passphrase" \
      --decrypt "$1"
  }
  decrypt_siva "$BUNDLE/data.tar.gpg" | ssh -o StrictHostKeyChecking=yes -- "$SIVA_RECOVERY_HOST" \
    'umask 077; dir=$(mktemp -d /root/siva-recovery-data.XXXXXXXX); tar -xf - -C "$dir" && printf "%s\n" "$dir"'
  decrypt_siva "$BUNDLE/config.tar.gpg" | ssh -o StrictHostKeyChecking=yes -- "$SIVA_RECOVERY_HOST" \
    'umask 077; dir=$(mktemp -d /root/siva-recovery-config.XXXXXXXX); tar -xf - -C "$dir" && printf "%s\n" "$dir"'
)
```

Use the staged dump and upload archive with the main recovery runbook.
Recreate Compose settings for the selected release and install the staged
application configurations with root ownership and mode `0600`. Library
assets, WhatsApp linked-device state, and Kaspi POS volume data require their
own recovery source. A laptop copy covers source VPS loss while the laptop and
its passphrase remain available.

[Database and uploads recovery runbook](backup-restore.md)
