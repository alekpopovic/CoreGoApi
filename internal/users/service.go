package users

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"time"
)

func Register(ctx context.Context, models data.Models, user *data.User) (*data.Token, error) {
	var token *data.Token

	err := models.Transaction(ctx, func(m data.Models) error {
		if err := m.Users.Insert(ctx, user); err != nil {
			return err
		}
		if err := m.Permissions.AddForUser(ctx, user.ID, "movies:read"); err != nil {
			return err
		}
		var tokenErr error
		token, tokenErr = m.Tokens.New(ctx, user.ID, 3*24*time.Hour, data.ScopeActivation)
		return tokenErr
	})

	return token, err
}

func SaveAndRevoke(ctx context.Context, models data.Models, user *data.User, scope string) error {
	return models.Transaction(ctx, func(m data.Models) error {
		if err := m.Users.Update(ctx, user); err != nil {
			return err
		}
		if scope == data.ScopePasswordReset {
			if err := m.Tokens.DeleteAllForUser(ctx, data.ScopeAuthentication, user.ID); err != nil {
				return err
			}
		}
		return m.Tokens.DeleteAllForUser(ctx, scope, user.ID)
	})
}
