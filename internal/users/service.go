package users

import (
	"context"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/jobs"
)

func Register(ctx context.Context, models data.Models, user *data.User) error {
	return models.Transaction(ctx, func(m data.Models) error {
		if err := m.Users.Insert(ctx, user); err != nil {
			return err
		}
		if err := m.Permissions.AddForUser(ctx, user.ID, "movies:read"); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, m.Users.DB, user.Email, "welcome")
	})
}

func SaveAndRevoke(ctx context.Context, models data.Models, user *data.User, scope string) error {
	return models.Transaction(ctx, func(m data.Models) error {
		if err := m.Users.Update(ctx, user); err != nil {
			return err
		}
		if scope == data.ScopePasswordReset {
			if err := m.SecurityNotice(ctx, user.ID, "password_changed"); err != nil {
				return err
			}
			if err := m.Tokens.RevokeAll(ctx, user.ID); err != nil {
				return err
			}
		}
		return m.Tokens.DeleteAllForUser(ctx, scope, user.ID)
	})
}
