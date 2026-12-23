package data

import (
	"context"
	"encoding/json"
	"time"
)

func (m Models) ListOrganizations(ctx context.Context, user, before int64, list *json.RawMessage, next *int64) error {
	return m.orgPage(ctx, "SELECT id,name,coalesce(custom_role,role) AS role FROM organizations JOIN members ON id=org_id WHERE user_id=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC", user, before, list, next)
}

// orgPage takes only model-defined SELECT statements ordered by descending ID.
func (m Models) orgPage(ctx context.Context, query string, id, before int64, record *json.RawMessage, next *int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "WITH page AS ("+query+` LIMIT 101)
 SELECT coalesce(jsonb_agg(item ORDER BY id DESC),'[]'),
 CASE WHEN (SELECT count(*) FROM page)>100 THEN min(id) ELSE 0 END
 FROM (SELECT * FROM page ORDER BY id DESC LIMIT 100) item`, id, before).Scan(record, next)
}
func (m Models) CreateOrganization(ctx context.Context, name string, user int64, id *int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "INSERT INTO organizations(name,owner_id) VALUES($1,$2) RETURNING id", name, user).Scan(id)
}
func (m Models) AddOwner(ctx context.Context, id int64, user int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, "INSERT INTO members VALUES($1,$2,'owner')", id, user)
	return err
}
func (m Models) ConsumeInvite(ctx context.Context, id int64, email string, role *string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "DELETE FROM invitations WHERE org_id=$1 AND email=$2 AND expiry>now() RETURNING role", id, email).Scan(role)
}
func (m Models) AddMember(ctx context.Context, id int64, user int64, role string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, "INSERT INTO members VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, user, role)
	return err
}
func (m Models) MemberRole(ctx context.Context, id int64, user int64, role *string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT CASE WHEN custom_role IS NULL THEN role WHEN (SELECT can_write FROM org_roles r WHERE r.org_id=m.org_id AND r.name=m.custom_role) THEN 'editor' ELSE 'reader' END FROM members m WHERE org_id=$1 AND user_id=$2 FOR SHARE", id, user).Scan(role)
}
func (m Models) ScopeOrganization(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, "SELECT set_config('corego.org',$1::bigint::text,true)", id)
	return err
}
func (m Models) Resources(ctx context.Context, id, before int64, record *json.RawMessage, next *int64) error {
	return m.orgPage(ctx, "SELECT id,payload FROM resources WHERE org_id=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC", id, before, record, next)
}
func (m Models) AddResource(ctx context.Context, id int64, payload string, resource *int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "INSERT INTO resources(org_id,payload) VALUES($1,$2) RETURNING id", id, payload).Scan(resource)
}
func (m Models) Organization(ctx context.Context, id int64, role string, record *json.RawMessage) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return m.Users.DB.QueryRowContext(ctx, "SELECT jsonb_build_object('id',id,'name',name,'settings',settings,'role',$2::text) FROM organizations WHERE id=$1", id, role).Scan(record)
}
func (m Models) OrganizationSettings(ctx context.Context, id int64, settings string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, "UPDATE organizations SET settings=$2 WHERE id=$1", id, settings)
	return err
}
func (m Models) Invite(ctx context.Context, id int64, email string, role string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, `INSERT INTO invitations(org_id,email,role) VALUES($1,$2,$3) ON CONFLICT(org_id,email) DO UPDATE SET role=$3,expiry=excluded.expiry`, id, email, role)
	return err
}
func (m Models) DeleteOrganization(ctx context.Context, id int64, owner int64) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, "DELETE FROM organizations WHERE id=$1 AND owner_id=$2", id, owner)
	return err
}
func (m Models) RemoveMember(ctx context.Context, id int64, member string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.Users.DB.ExecContext(ctx, "DELETE FROM members WHERE org_id=$1 AND user_id::text=$2 AND role<>'owner'", id, member)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrRecordNotFound
	}
	return err
}

// Usage locks the quota owner before counting. Call inside the write transaction
// after setting the organization scope for resource requests.
func (m Models) Usage(ctx context.Context, user, org int64) (owner int64, count int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	db := m.Users.DB
	if org == 0 {
		err = db.QueryRowContext(ctx, "SELECT id FROM users WHERE id=$1 FOR NO KEY UPDATE", user).Scan(&owner)
		if err == nil {
			err = db.QueryRowContext(ctx, "SELECT count(*) FROM organizations WHERE owner_id=$1", owner).Scan(&count)
		}
	} else {
		err = db.QueryRowContext(ctx, "SELECT owner_id FROM organizations WHERE id=$1 FOR NO KEY UPDATE", org).Scan(&owner)
		if err == nil {
			err = db.QueryRowContext(ctx, "SELECT count(*) FROM resources WHERE org_id=$1", org).Scan(&count)
		}
	}
	return
}
