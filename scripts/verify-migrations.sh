#!/usr/bin/env bash
# Verify the previous release on a private PostgreSQL instance with real rows.
set -euo pipefail
cd "$(dirname "$0")/.."
db=$(docker run -d --rm --network=none -e POSTGRES_PASSWORD=local_test postgres:16)
trap 'docker stop "$db" >/dev/null' EXIT
for i in {1..60};do
 if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null;then break;fi
 sleep 0.5
done
sql(){
 docker exec -i "$db" psql -XqtA -U postgres -d "${1:-postgres}" -v ON_ERROR_STOP=1
}
snapshot(){
 docker exec "$db" pg_dump -U postgres --no-owner --no-privileges "$1" |
   sed -E '/^\\(un)?restrict /d' | sha256sum | cut -d' ' -f1
}
base=56
up=(migrations/*.up.sql)
down=(migrations/*.down.sql)
(( ${#up[@]} == ${#down[@]} && ${#up[@]} >= base ))
for ((i=0;i<${#up[@]};i++));do
 [[ ${up[i]%.up.sql} == "${down[i]%.down.sql}" ]]
 [[ ${up[i]} == migrations/$(printf %06d "$((i+1))")_*.up.sql ]]
 if ((i<base));then sql <"${up[i]}";fi
done
sql <<'SQL'
INSERT INTO users(name,email,password_hash,activated) VALUES('Owner','owner@example.invalid','fixture',true);
INSERT INTO organizations(name,owner_id) VALUES('Before upgrade',1);
INSERT INTO members VALUES(1,1,'owner');
INSERT INTO invitations(org_id,email,role) VALUES(1,'reader@example.invalid','reader');
INSERT INTO resources(org_id,payload) VALUES(1,'{"kept":true}');
INSERT INTO billing_accounts(user_id,reference) VALUES(1,'team');
INSERT INTO subscriptions(id,user_id,event_id,organization,status,tier,occurred_at,valid_until)
 VALUES('sub_upgrade',1,'evt_seed',1,'active','business',now(),now()+interval '1 month');
INSERT INTO plan_changes(subscription_id,plan,price,seats,due)
 VALUES('sub_upgrade','business','pri_next',3,now()+interval '1 day');
INSERT INTO payments(id,reference,status,currency,total,updated_at,organization) VALUES('txn_saved','team','completed','USD','2000',now(),1);
SQL
before=$(snapshot postgres)
upgrade(){
 for ((i=base;i<${#up[@]};i++));do sql <"${up[i]}";done
 [[ $(sql <<<"SELECT count(*) FROM change_history WHERE subscription_id='sub_upgrade' AND seats=3") == 1 ]]
 [[ $(sql <<<"SELECT required_seats(1)") == 1 ]]
}
upgrade
for ((i=${#down[@]}-1;i>=base;i--));do sql <"${down[i]}";done
[[ $(snapshot postgres) == "$before" ]]
upgrade
echo 'Migration pairs preserved the pre-upgrade schema and data through rollback and reapplication'
