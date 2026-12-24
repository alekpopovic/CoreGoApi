#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
db=$(docker run -d --rm -e POSTGRES_PASSWORD=local_test -p 127.0.0.1::5432 postgres:16)
trap 'docker stop "$db" >/dev/null' EXIT
for i in {1..60}; do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 0.5
done
apply_sql() {
  docker exec -i "$db" psql -X -U postgres -q -v ON_ERROR_STOP=1 < "$1"
}
files=(migrations/*.down.sql)
for file in migrations/*.up.sql; do apply_sql "$file"; done
apply_sql scripts/plans.sql
apply_sql scripts/rls.sql
export TEST_DB_DSN="postgres://postgres:local_test@$(docker port "$db" 5432/tcp)/postgres?sslmode=disable"
# Keep background workers away from the HTTP tests' queue fixtures.
docker exec "$db" createdb -U postgres worker_tests
export TEST_WORKER_DSN="${TEST_DB_DSN%/postgres\?*}/worker_tests?sslmode=disable"
# Full race and coverage instrumentation with real password hashing can
# exceed Go's ten-minute package timeout on shared CI runners.
go test -count=1 -race -timeout=18m "$@" ./...
for ((i=${#files[@]}-1; i>=0; i--)); do apply_sql "${files[i]}"; done
export GO_API_DB_DSN="$TEST_DB_DSN" GO_API_HOME="$PWD"
go run ./cmd/migrate up
go run ./cmd/migrate down
go run ./cmd/migrate up
