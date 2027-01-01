#!/usr/bin/env bash
# Copies the whole site database to an empty one on another host, and checks
# that every table arrived. The old database is only read. Needs Docker.
set -euo pipefail

image=postgres:16
docker info >/dev/null 2>&1 || { echo "Docker isn't running. Open Docker and try again."; exit 1; }

# Connection strings hold passwords: they aren't shown, stored or put in the
# command line.
if [ -z "${FROM_URL:-}" ]; then read -rsp "Old database, external connection string (hidden): " FROM_URL; echo; fi
if [ -z "${TO_URL:-}" ]; then read -rsp "New database, direct connection string (hidden): " TO_URL; echo; fi
export FROM_URL TO_URL
[ -n "$FROM_URL" ] && [ -n "$TO_URL" ] || { echo "Both are needed."; exit 1; }
[ "$FROM_URL" != "$TO_URL" ] || { echo "Those are the same database."; exit 1; }
case "$TO_URL" in *-pooler.*) echo "The new one is a pooled connection. Turn connection pooling off and copy the direct one."; exit 1;; esac

pg() { docker run --rm -i ${DOCKER_ARGS:-} -e FROM_URL -e TO_URL "$image" bash -c "$1"; }

count='select coalesce(sum(1), 0) from information_schema.tables where table_schema = $$public$$'
rows='select table_name, (xpath($$/row/n/text()$$, query_to_xml(format($$select count(*) as n from public.%I$$, table_name), false, true, $$$$)))[1]::text
  from information_schema.tables where table_schema = $$public$$ and table_type = $$BASE TABLE$$ order by 1'
export_sql() { printf '%s' "$1" | docker run --rm -i ${DOCKER_ARGS:-} -e FROM_URL -e TO_URL "$image" bash -c "psql \"\$$2\" -XAtq -v ON_ERROR_STOP=1 -f -"; }

echo "Checking both databases..."
before=$(export_sql "$rows" FROM_URL) || { echo "Couldn't read the old database."; exit 1; }
[ -n "$before" ] || { echo "The old database has no tables."; exit 1; }
tables=$(export_sql "$count" TO_URL) || { echo "Couldn't reach the new database."; exit 1; }
[ "$tables" = 0 ] || { echo "The new database isn't empty, so nothing was copied."; exit 1; }

backup="$HOME/theticketing-$(date +%Y%m%d-%H%M%S).dump"
(umask 077; pg 'pg_dump -Fc --no-owner --no-acl -n public "$FROM_URL"' > "$backup")
echo "Backup saved: $backup (it holds people's details, so keep it private)"

# "public" already exists in the new database; everything else is created.
# One transaction: it all arrives or none of it does.
pg 'cat > /tmp/d && pg_restore -l /tmp/d | grep -v " SCHEMA - public " > /tmp/l && pg_restore --no-owner --no-acl --exit-on-error --single-transaction -L /tmp/l -d "$TO_URL" /tmp/d' < "$backup"

after=$(export_sql "$rows" TO_URL)
if [ "$before" != "$after" ]; then
  echo "The row counts differ. Don't switch over."
  diff <(echo "$before") <(echo "$after") || true
  exit 1
fi
echo "$after" | awk -F'|' '{printf "  %-22s %s rows\n", $1, $2}'
echo "Done. Every table matches."
