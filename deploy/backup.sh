#!/usr/bin/env bash
# Nightly backup: the database (pg_dump custom format) and product photos.
# Run on the VPS from anywhere; files land in deploy/backups/ (or BACKUP_DIR).
# Cron example (02:30 every night):
#   30 2 * * * /opt/kantemba360/deploy/backup.sh >> /var/log/kantemba360-backup.log 2>&1
# Copy deploy/backups/ off the server too (see DEPLOY.md): a backup on the
# same disk is lost with the disk.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
compose=(docker compose -f "$here/compose.yml" --env-file "$here/.env")
keep_days="$(grep -E '^BACKUP_KEEP_DAYS=' "$here/.env" 2>/dev/null | cut -d= -f2 || true)"
keep_days="${keep_days:-14}"
dir="${BACKUP_DIR:-$here/backups}"
stamp="$(date +%Y%m%d-%H%M%S)"

mkdir -p "$dir"
chmod 700 "$dir"

echo "$(date -Is) backing up database"
"${compose[@]}" exec -T postgres pg_dump -U postgres -d kantemba360 -Fc > "$dir/db-$stamp.dump.part"
mv "$dir/db-$stamp.dump.part" "$dir/db-$stamp.dump"

echo "$(date -Is) backing up product photos"
"${compose[@]}" run --rm --no-deps -T --user root -v "$dir:/backup" api \
  tar czf "/backup/media-$stamp.tar.gz.part" -C /data .
mv "$dir/media-$stamp.tar.gz.part" "$dir/media-$stamp.tar.gz"

# A dump that pg_restore can't list is not a backup.
"${compose[@]}" exec -T postgres pg_restore --list < "$dir/db-$stamp.dump" > /dev/null

find "$dir" -maxdepth 1 -type f \( -name 'db-*.dump' -o -name 'media-*.tar.gz' \) -mtime +"$keep_days" -delete
find "$dir" -maxdepth 1 -type f -name '*.part' -mmin +60 -delete

echo "$(date -Is) done: db-$stamp.dump, media-$stamp.tar.gz (keeping $keep_days days)"
