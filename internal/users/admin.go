package users

import (
	"context"

	"api.codepop.co.rs/internal/data"
)

func SetRoles(ctx context.Context, m data.Models, actor, id int64, roles []string) error {
	if len(roles) == 0 {
		return ErrRole
	}
	seen := make(map[string]bool)
	for _, role := range roles {
		if role == "" || seen[role] {
			return ErrRole
		}
		seen[role] = true
	}
	return m.ReplaceRoles(ctx, actor, id, roles)
}

func List(ctx context.Context, m data.Models, after int64) ([]data.User, error) {
	return m.ListUsers(ctx, after)
}

var ErrRole = data.ErrRole
