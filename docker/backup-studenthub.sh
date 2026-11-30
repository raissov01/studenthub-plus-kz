#!/bin/sh
set -eu
umask 077

backup_dir=/opt/studenthub/backups
backup_date=$(date +%F)

test ! -L "$backup_dir"
mkdir -p -m 0700 "$backup_dir"
chmod 0700 "$backup_dir"

staging_dir=$(mktemp -d "$backup_dir/.studenthub-XXXXXXXX")
cleanup() {
  rm -f "$staging_dir/database.dump" "$staging_dir/uploads.tgz"
  rmdir "$staging_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker exec studenthub-postgres pg_dump -U studenthub -Fc studenthub > "$staging_dir/database.dump"
tar czf "$staging_dir/uploads.tgz" -C /opt/studenthub uploads

mv -fT "$staging_dir/database.dump" "$backup_dir/studenthub-$backup_date.dump"
mv -fT "$staging_dir/uploads.tgz" "$backup_dir/uploads-$backup_date.tgz"

find "$backup_dir" -maxdepth 1 -type f \( -name 'studenthub-*.dump' -o -name 'uploads-*.tgz' \) -mtime +14 -delete
