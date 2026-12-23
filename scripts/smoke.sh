#!/bin/bash
set -euo pipefail
image=${API_IMAGE:-coregoapi:local}
net=corego-smoke-$$
docker network create "$net" >/dev/null
cleanup() {
  for id in "${api:-}" "${mail:-}" "${db:-}"; do
    if [[ -n "$id" ]]; then docker stop -t 25 "$id" >/dev/null || true; fi
  done
  docker network rm "$net" >/dev/null
}
trap cleanup EXIT
db=$(docker run -d --rm --network "$net" --network-alias db -e POSTGRES_PASSWORD=local_test postgres:16)
mail=$(docker run -d --rm --network "$net" --network-alias mail -p 127.0.0.1::8025 axllent/mailpit:v1.33.1)
for i in {1..60}; do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 0.5
done
opts=(--network "$net" --read-only --cap-drop=ALL --security-opt no-new-privileges --rm
  -e GO_API_DB_DSN=postgres://postgres:local_test@db/postgres?sslmode=disable)
docker run "${opts[@]}" --entrypoint /app/migrate "$image" up
extra=()
flags=()
if [[ -n "${ISOLATED_LOAD:-}" ]]; then extra=(--network-alias api); flags=(-limiter-enabled=false); fi
api=$(docker run -d "${opts[@]}" "${extra[@]}" -e SMTP_HOST=mail -e SMTP_PORT=1025 -p 127.0.0.1::4000 "$image" "${flags[@]}")
test "$(docker inspect -f '{{.Config.User}}' "$api")" = "65532:65532"
url=http://$(docker port "$api" 4000/tcp)
inbox=http://$(docker port "$mail" 8025/tcp)
curl -fsS --retry-connrefused --retry 5 "$url/readyz"
docker exec "$api" /app/probe
test "$(curl -s -o /dev/null -w '%{http_code}' "$url/docs")" = 404
curl -fsS -H 'Content-Type: application/json' -d '{"name":"Smoke","email":"test@example.org","password":"local-test-only"}' "$url/v1/users" >/dev/null
for i in {1..15}; do
  if curl -fsS "$inbox/api/v1/messages" | grep -q 'test@example.org'; then break; fi
  sleep 1
done
curl -fsS "$inbox/api/v1/messages" | grep -q 'test@example.org'
docker exec -i -e PGDATABASE=postgres -e PGUSER=postgres -e BACKUP_DIR=/tmp/check "$db" sh -s < scripts/backup.sh
archive=$(docker exec "$db" sh -ec 'ls /tmp/check/*.dump')
docker exec -i -e PGUSER=postgres "$db" sh -s -- "$archive" restored < scripts/restore.sh
test "$(docker exec "$db" psql -U postgres -d restored -Atc 'SELECT count(*) FROM users')" = 1
if [[ -n "${ISOLATED_LOAD:-}" ]]; then
  docker exec "$db" psql -U postgres -q -v ON_ERROR_STOP=1 -c "UPDATE users SET activated=true"
  docker run --rm --network "$net" -v "$PWD/tests/load:/load:ro" \
    -e PROFILE="$ISOLATED_LOAD" -e URL=http://api:4000 -e ISOLATED=true \
    grafana/k6:1.0.0 run /load/api.js
fi
exit_status=$(mktemp)
docker wait "$api" > "$exit_status" &
waiter=$!
docker stop -t 25 "$api" >/dev/null
wait "$waiter"
test "$(cat "$exit_status")" = 0
unlink "$exit_status"
api=""
echo 'Production image, registration, SMTP and backup restore passed'
