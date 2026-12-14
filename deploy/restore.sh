#!/usr/bin/env bash
# Restores a backup made by backup.sh. This REPLACES the live database and,
# when a media file is given, the product photos.
#   deploy/restore.sh deploy/backups/db-20261214-023000.dump [deploy/backups/media-20261214-023000.tar.gz]
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
compose=(docker compose -f "$here/compose.yml" --env-file "$here/.env")
db="${1:?usage: restore.sh DB_DUMP [MEDIA_TAR_GZ]}"
media="${2:-}"

[ -f "$db" ] || { echo "no such file: $db" >&2; exit 1; }
[ -z "$media" ] || [ -f "$media" ] || { echo "no such file: $media" >&2; exit 1; }

echo "This replaces the live database with $db${media:+ and the photos with $media}."
read -r -p "Type restore to go on: " answer
[ "$answer" = "restore" ] || { echo "stopped, nothing changed"; exit 1; }

echo "stopping api, worker and caddy"
"${compose[@]}" stop caddy api worker
"${compose[@]}" up -d postgres

echo "restoring database"
# The row-level security role lives outside the dump; make sure it exists
# (on a new server the migration that creates it hasn't run).
"${compose[@]}" exec -T postgres psql -U postgres -d kantemba360 -v ON_ERROR_STOP=1 -q -c \
  "DO \$\$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'kantemba_app') THEN CREATE ROLE kantemba_app NOLOGIN; END IF; END \$\$; GRANT kantemba_app TO postgres;"
# One transaction: if anything fails, the database is left as it was.
"${compose[@]}" exec -T postgres pg_restore -U postgres -d kantemba360 --clean --if-exists --no-owner --single-transaction < "$db"

if [ -n "$media" ]; then
  echo "restoring product photos"
  media_dir="$(cd "$(dirname "$media")" && pwd)"
  "${compose[@]}" run --rm --no-deps -T --user root -v "$media_dir:/backup:ro" api \
    sh -c "find /data -mindepth 1 -delete && tar xzf /backup/$(basename "$media") -C /data && chown -R app:app /data"
fi

echo "starting everything (migrations run first)"
"${compose[@]}" up -d
echo "done"
