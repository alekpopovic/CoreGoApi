#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
network="corego-replicas-$$"
image=coregoapi:local
docker network create --internal "$network" >/dev/null
ids=()
cleanup_replicas(){
  if [[ -n ${paused:-} ]];then docker unpause "$paused" >/dev/null || true;fi
  if (("${#ids[@]}")); then docker stop -t 20 "${ids[@]}" >/dev/null || true; fi
  docker network rm "$network" >/dev/null
}
trap cleanup_replicas EXIT
start_replica(){
  ids+=("$(docker run --rm -d --network "$network" --network-alias "$1" "${@:2}")")
}
start_replica db -e POSTGRES_PASSWORD=local_test postgres:16
db=${ids[0]}
start_replica mail axllent/mailpit:v1.33.1
start_replica cache redis:7.4-alpine
for i in {1..50};do docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null && break; sleep 1;done
opts=(-e GO_API_DB_DSN=postgres://postgres:local_test@db/postgres?sslmode=disable -e SMTP_HOST=mail -e GO_API_ENV=test)
docker run --rm --network "$network" "${opts[@]}" --entrypoint /app/migrate "$image" up
cache=${ids[2]}
for replica in first second;do
  start_replica "$replica" "${opts[@]}" -e GO_API_FEATURES=billing,quotas -e REDIS_URL=redis://cache:6379 \
    -e PADDLE_SANDBOX_API_KEY=fixture -e PADDLE_SANDBOX_WEBHOOK_SECRET=fixture -e PADDLE_SANDBOX_PRICE_ID=pri_fixture \
    -e EXTERNAL_WORKER=true "$image" -limiter-enabled=false
  if [[ "$replica" == first ]];then primary=${ids[-1]};fi
  docker exec "${ids[-1]}" /app/probe || { sleep 2; docker exec "${ids[-1]}" /app/probe; }
  start_replica "worker-$replica" "${opts[@]}" --no-healthcheck --entrypoint /app/worker "$image" -workers=2
done
load_accounts(){
  docker run --rm --network "$network" -v "$PWD/tests/load:/load:ro" -e PHASE="$1" grafana/k6:1.0.0 run --quiet /load/accounts.js
}
load_accounts register
for i in {1..30};do
  [[ $(docker exec "$db" psql -U postgres -Atc 'SELECT count(*) FROM mail_jobs') == 0 ]] && break
  sleep 1
done
docker exec -i "$db" psql -U postgres -q -v ON_ERROR_STOP=1 <<'SQL'
DO $$ BEGIN
 IF (SELECT count(*) FROM users)<>32 OR EXISTS (SELECT FROM mail_jobs) THEN RAISE EXCEPTION 'queue did not drain'; END IF;
END $$;
UPDATE users SET activated=true;
INSERT INTO billing_accounts(user_id,reference) SELECT id,'demo'||id FROM users;
CREATE FUNCTION fixture_subscription() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO subscriptions(id,user_id,status,valid_until,occurred_at,event_id,organization,tier,seats)
 VALUES('sub_'||new.id,new.owner_id,'active',now()+interval '1 month',now(),'evt_'||new.id,new.id,'business',1);
 RETURN new;
END $$;
CREATE TRIGGER add_fixture AFTER INSERT ON organizations FOR EACH ROW EXECUTE FUNCTION fixture_subscription();
SQL
load_accounts login
for id in "${ids[@]}";do [[ $(docker inspect -f '{{.State.Running}}' "$id") == true ]];done
echo 'Two APIs, two worker processes, shared PostgreSQL, Redis and Mailpit passed'

# A synthetic write test session on this disposable network.
export WRITE_SESSION
WRITE_SESSION=$(openssl rand -hex 13)
digest=$(printf %s "$WRITE_SESSION"|sha256sum|cut -d' ' -f1)
docker exec -i "$db" psql -q -U postgres -v ON_ERROR_STOP=1 <<SQL
INSERT INTO users_permissions SELECT 1,id FROM permissions WHERE code='movies:write' ON CONFLICT DO NOTHING;
INSERT INTO tokens(hash,user_id,expiry,scope) VALUES(decode('$digest','hex'),1,now()+interval '5 minutes','authentication');
SQL
check_writes(){
 docker run --rm --network "$network" -v "$PWD/tests/load:/load:ro" -e WRITE_SESSION -e PHASE="$1" grafana/k6:1.0.0 run --quiet --log-output=none /load/failover.js
}
check_writes failover &
loadpid=$!
for i in {1..40}; do
 [[ $(docker exec "$db" psql -U postgres -Atc 'SELECT count(*) FROM movies') -ge 4 ]] && break
 sleep 0.25
done
docker kill "$primary" >/dev/null
unset 'ids[3]'
wait "$loadpid"
[[ $(docker exec "$db" psql -U postgres -Atc 'SELECT count(*) FROM movies') == 80 ]]
echo 'Killing one API during active retries preserved 80 unique writes'

# With mandatory Redis rate limiting, the API must decline writes during an outage.
start_replica guarded "${opts[@]}" -e REDIS_URL=redis://cache:6379 -e EXTERNAL_WORKER=true "$image" -limiter-rps=50 -limiter-burst=100
guarded=${ids[-1]}
wait_ready(){
 for i in {1..25};do
  if docker exec "$guarded" /app/probe >/dev/null 2>&1;then return;fi
  sleep 1
 done
 return 1
}
wait_ready
for service in redis postgres; do
 if [[ "$service" == redis ]];then paused=$cache;else paused=$db;fi
 docker pause "$paused" >/dev/null
 check_writes "$service-down"
 docker unpause "$paused" >/dev/null
 paused=
 wait_ready
 check_writes "$service-up"
done
[[ $(docker exec "$db" psql -U postgres -Atc 'SELECT count(*) FROM movies') == 82 ]]
echo 'Redis and PostgreSQL outages recovered without duplicate movies'
