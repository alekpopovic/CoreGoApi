#!/bin/sh
# Restore only to a newly created database. Never overwrite an existing target.
set -eu
archive=${1:?Usage: restore.sh archive.dump new_database}
target=${2:?Supply a new database name}
case "$target" in *[!a-z0-9_]*|[0-9]*|postgres|template0|template1) echo "Invalid restore target" >&2; exit 2;; esac
[ "${#target}" -le 63 ] || exit 2
pg_restore --list "$archive" >/dev/null
createdb --template=template0 "$target"
pg_restore --exit-on-error --single-transaction --no-owner --no-privileges --dbname="$target" "$archive"
psql -X --dbname="$target" -v ON_ERROR_STOP=1 -qc 'SELECT id FROM users LIMIT 0' >/dev/null
echo "Restore verified. Review roles and grants before switching traffic."
