package data

import (
	"context"
	"fmt"
)

// DemoWorkspace populates a freshly created local fixture inside its caller's
// transaction. Synthetic billing IDs cannot resolve to provider objects.
func (m Models) DemoWorkspace(ctx context.Context, owner, member int64, count int) error {
	db := m.Users.DB
	ref := fmt.Sprintf("local_demo_%d", owner)
	if _, err := db.ExecContext(ctx, "INSERT INTO billing_accounts(user_id,reference) VALUES($1,$2)", owner, ref); err != nil {
		return err
	}
	for _, p := range []struct {
		tier, status      string
		seats, unit, days int
	}{{"pro", "active", 1, 1000, 30}, {"business", "active", 2, 2000, 30}, {"enterprise", "trialing", 2, 5000, 14}} {
		var org int64
		if p.tier != "pro" {
			if e := m.CreateOrganization(ctx, "Demo · "+p.tier, owner, &org); e != nil {
				return e
			}
			if e := m.AddOwner(ctx, org, owner); e != nil {
				return e
			}
			if e := m.AddMember(ctx, org, member, "editor"); e != nil {
				return e
			}
			if e := m.ScopeOrganization(ctx, org); e != nil {
				return e
			}
			if e := m.Invite(ctx, org, "guest@example.invalid", "reader"); e != nil {
				return e
			}
			if _, e := db.ExecContext(ctx, `INSERT INTO resources(org_id,payload) SELECT $1,jsonb_build_object('project',i,'phase','review') FROM generate_series(1,$2::int)i`, org, count); e != nil {
				return e
			}
			if e := m.OrgEvent(ctx, org, owner, "create"); e != nil {
				return e
			}
		}
		sub := ref + "_" + p.tier
		if _, e := db.ExecContext(ctx, `INSERT INTO subscriptions(id,user_id,event_id,status,valid_until,occurred_at,organization,tier,seats,currency,annual_minor)
 VALUES($1,$2,$1,$3,now()+make_interval(days=>$4),now(),$5,$6,$7,'USD',$8)`, sub, owner, p.status, p.days, org, p.tier, p.seats, p.unit*p.seats*12); e != nil {
			return e
		}
		if _, e := db.ExecContext(ctx, `INSERT INTO subscription_history(subscription_id,at_time,status,tier,seats)
 SELECT id,occurred_at,status,tier,seats FROM subscriptions WHERE id=$1`, sub); e != nil {
			return e
		}
		if p.status == "trialing" {
			if _, e := db.ExecContext(ctx, "INSERT INTO trial_claims VALUES($1,$2,now())", org, sub); e != nil {
				return e
			}
		} else if _, e := db.ExecContext(ctx, `INSERT INTO payments(id,reference,status,total,currency,updated_at,organization,fee_minor,tax_minor,earnings_minor)
 SELECT $1::text||'_'||i,$2,'completed',$3::int::text,'USD',now()-make_interval(months=>i),$4,100,0,$3::int-100 FROM generate_series(0,5)i`, sub, ref, p.unit*p.seats, org); e != nil {
			return e
		}
	}
	for _, q := range []string{
		`INSERT INTO movies(title,year,genres) SELECT 'Local demo '||i,2000+i%25,ARRAY['drama'] FROM generate_series(1,$2::int)i WHERE $1::bigint>0`,
		`INSERT INTO login_history(user_id,device,created_at) SELECT $1,'Demo browser',now()-make_interval(hours=>i) FROM generate_series(1,$2::int)i`,
	} {
		if _, e := db.ExecContext(ctx, q, owner, count); e != nil {
			return e
		}
	}
	for _, q := range []string{
		`INSERT INTO user_roles(user_id,role) VALUES($1,'editor')`,
		`INSERT INTO notification_prefs(user_id,email) VALUES($1,false)`,
		`WITH notice AS (INSERT INTO notices(user_id,message,event) VALUES($1,'Local device sign-in','new_device') RETURNING id) INSERT INTO deliveries(notice_id,channel,sent,attempts) SELECT id,'email',now(),1 FROM notice`,
		`INSERT INTO consent_events(account,purpose,policy_version,granted) VALUES($1,'analytics','demo',false)`,
		`INSERT INTO files(id,owner,public,mime,content,remote,size_bytes) VALUES('demo_'||$1::bigint,$1,false,'text/plain','Local demo',false,10)`,
		`INSERT INTO audit_events(actor,method,path,status) VALUES($1,'POST','/v1/organizations',201)`,
		`INSERT INTO exports(owner,high_water,profile,done) SELECT id,0,jsonb_build_object('name',name),true FROM users WHERE id=$1`,
	} {
		if _, e := db.ExecContext(ctx, q, owner); e != nil {
			return e
		}
	}
	return nil
}
