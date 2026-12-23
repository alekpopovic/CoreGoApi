#!/bin/sh
set -eu
: "${PGDATABASE:?Set database and libpq connection variables}"
umask 077
dir=${BACKUP_DIR:-backups}
mkdir -p "$dir"
file="$dir/corego-$(date -u +%Y%m%dT%H%M%SZ).dump"
pg_dump -Fc -f "$file.partial"
pg_restore --list "$file.partial" >/dev/null
mv "$file.partial" "$file"
