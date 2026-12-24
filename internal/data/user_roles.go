package data

import (
	"context"
	"github.com/lib/pq"
	"time"
)

func (m Models) ReplaceRoles(ctx context.Context, actor, id int64, roles []string) error {
	return m.Transaction(ctx, func(tx Models) error {
		res, err := tx.Users.DB.ExecContext(ctx, "UPDATE users SET version=version+1 WHERE id=$1", id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrRecordNotFound
		}
		if _, err = tx.Users.DB.ExecContext(ctx, `INSERT INTO role_history(actor,account,previous,assigned) VALUES($1,$2,ARRAY(SELECT role FROM user_roles WHERE user_id=$2 ORDER BY role),$3)`, actor, id, pq.Array(roles)); err != nil {
			return err
		}
		if _, err := tx.Users.DB.ExecContext(ctx, `DELETE FROM users_permissions WHERE user_id=$1 AND permission_id IN
 (SELECT id FROM permissions WHERE code IN ('movies:read','movies:write','users:manage','admin:reports','admin:audit','admin:operations'))`, id); err != nil {
			return err
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "DELETE FROM user_roles WHERE user_id=$1", id); err != nil {
			return err
		}
		res, err = tx.Users.DB.ExecContext(ctx, "INSERT INTO user_roles SELECT $1,name FROM roles WHERE name=ANY($2)", id, pq.Array(roles))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != int64(len(roles)) {
			return ErrRole
		}
		return tx.Tokens.RevokeAll(ctx, id)
	})
}

func (m Models) ListUsers(ctx context.Context, after int64) ([]User, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := m.DB.QueryContext(ctx, "SELECT id,created_at,name,email,activated FROM users WHERE id>$1 ORDER BY id LIMIT 50", after)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.CreatedAt, &u.Name, &u.Email, &u.Activated); err != nil {
			return nil, err
		}
		result = append(result, u)
	}
	return result, rows.Err()
}
