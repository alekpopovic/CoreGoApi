package users

import (
	"context"

	"api.codepop.co.rs/internal/data"
)

var roles = map[string][]string{
	"reader": {"movies:read"},
	"editor": {"movies:read", "movies:write"},
	"admin":  {"movies:read", "movies:write", "users:manage"},
}

func SetRole(ctx context.Context, m data.Models, id int64, role string) error {
	codes, ok := roles[role]
	if !ok {
		return data.ErrRecordNotFound
	}
	return m.Transaction(ctx, func(tx data.Models) error {
		res, err := tx.Users.DB.ExecContext(ctx, "UPDATE users SET version=version+1 WHERE id=$1", id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return data.ErrRecordNotFound
		}
		if _, err := tx.Users.DB.ExecContext(ctx, `DELETE FROM users_permissions WHERE user_id=$1 AND permission_id IN
 (SELECT id FROM permissions WHERE code IN ('movies:read','movies:write','users:manage'))`, id); err != nil {
			return err
		}
		if err := tx.Permissions.AddForUser(ctx, id, codes...); err != nil {
			return err
		}
		return tx.Tokens.RevokeAll(ctx, id)
	})
}

func List(ctx context.Context, m data.Models, after int64) ([]data.User, error) {
	rows, err := m.DB.QueryContext(ctx, "SELECT id,created_at,name,email,activated FROM users WHERE id>$1 ORDER BY id LIMIT 50", after)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []data.User{}
	for rows.Next() {
		var u data.User
		if err := rows.Scan(&u.ID, &u.CreatedAt, &u.Name, &u.Email, &u.Activated); err != nil {
			return nil, err
		}
		result = append(result, u)
	}
	return result, rows.Err()
}
