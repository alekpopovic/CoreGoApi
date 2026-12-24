#!/usr/bin/env bash
set -euo pipefail
mkdir -p tmp/browser
npm install --prefix tmp/browser --ignore-scripts --no-audit --no-fund playwright-core@1.66.1
export NODE_PATH="$PWD/tmp/browser/node_modules"
node "$NODE_PATH/playwright-core/cli.js" install --only-shell chromium
net=corego-browser-$$
docker network create "$net" >/dev/null
cleanup_browser_test(){
 for id in "${api:-}" "${db:-}";do if [ -n "$id" ];then docker stop "$id" >/dev/null;fi;done
 docker network rm "$net" >/dev/null
}
trap cleanup_browser_test EXIT
db=$(docker run --rm -d --network "$net" --network-alias db -e POSTGRES_PASSWORD=local_test postgres:16)
for _ in {1..60}; do
 if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
 sleep 1
done
opts=(--network "$net" --rm -e GO_API_DB_DSN=postgres://postgres:local_test@db/postgres?sslmode=disable)
docker run "${opts[@]}" --entrypoint /app/migrate coregoapi:local up
export FIXTURE=$(openssl rand -hex 13)
digest=$(printf %s "$FIXTURE"|sha256sum|cut -d' ' -f1)
docker exec -i "$db" psql -U postgres -q -v ON_ERROR_STOP=1 <<SQL
INSERT INTO users(name,email,password_hash,activated) VALUES ('Demo','demo@example.org','fixture',true);
INSERT INTO organizations(name,owner_id) SELECT 'Org '||i,1 FROM generate_series(1,73)i;
INSERT INTO users_permissions SELECT 1,id FROM permissions WHERE code='users:manage';
INSERT INTO tokens(hash,user_id,expiry,scope) VALUES(decode('$digest','hex'),1,now()+interval '1 minute','authentication');
INSERT INTO billing_accounts(user_id,reference) VALUES(1,'demo');
INSERT INTO payments(id,reference,status,total,currency,updated_at,organization) VALUES
 ('txn_graph_1','demo','completed','2000','USD',now(),0),
 ('txn_graph_2','demo','completed','1500','EUR',now(),0);
INSERT INTO notices(user_id,message) VALUES(1,'fixture');
INSERT INTO deliveries(notice_id,channel,failed_at,last_error) VALUES(1,'email',now(),'transport failed');
SQL
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
export TEST_URL=http://localhost:$port
api=$(docker run -d "${opts[@]}" -e GO_API_ENV=test -e GO_API_FEATURES=dashboard -e EXTERNAL_WORKER=true -e GO_API_LIMITER_ENABLED=false -e WEBAUTHN_RP_ID=localhost -e WEBAUTHN_ORIGIN="$TEST_URL" -p "127.0.0.1:$port:4000" coregoapi:local)
curl -fsS --retry 6 --retry-all-errors --retry-delay 1 "$TEST_URL/readyz"
node tests/browser/real.js
docker exec -i "$db" psql -U postgres -q -v ON_ERROR_STOP=1 <<'SQL'
DELETE FROM users_permissions WHERE user_id=1;
INSERT INTO users_permissions SELECT 1,id FROM permissions WHERE code='admin:reports';
SQL
node tests/browser/operator.js
curl -fs -d '{"name":"Fixture","email":"test@example.org","password":"example-password"}' "$TEST_URL/v1/users" >/dev/null
docker exec "$db" psql -U postgres -q -c 'UPDATE users SET activated=true WHERE id<>1'
export FIXTURE=$(curl -fs -d '{"email":"test@example.org","password":"example-password"}' "$TEST_URL/v1/tokens/authentication"|python3 -c 'import json,sys;print(json.load(sys.stdin)["authentication_token"]["token"])')
node tests/browser/wa.js
