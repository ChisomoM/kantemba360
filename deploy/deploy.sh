#!/usr/bin/env bash
# Updates the VPS to the latest main and restarts what changed. Migrations
# run before the api and worker start. Run on the VPS, or let the Deploy
# workflow run it over SSH.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/.." && pwd)"
compose=(docker compose -f "$here/compose.yml" --env-file "$here/.env")

[ -f "$here/.env" ] || { echo "deploy/.env is missing: copy deploy/.env.example and fill it in" >&2; exit 1; }

cd "$repo"
git fetch --quiet origin main
git merge --ff-only origin/main
echo "now at $(git log -1 --format='%h %s')"

"${compose[@]}" build --pull
"${compose[@]}" up -d --remove-orphans
"${compose[@]}" ps

# Wait for the API to answer through Caddy's private network.
for _ in $(seq 1 30); do
  if "${compose[@]}" exec -T api wget -qO- http://localhost:8080/api/v1/health > /dev/null 2>&1; then
    echo "api is healthy"
    docker image prune -f > /dev/null
    exit 0
  fi
  sleep 2
done
echo "api did not become healthy; recent logs:" >&2
"${compose[@]}" logs --tail 50 migrate api >&2
exit 1
