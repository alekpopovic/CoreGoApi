package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"api.codepop.co.rs/internal/data"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

var ErrInvalid = errors.New("invalid credentials")

type Service struct {
	Models data.Models
	Key    []byte
}

// Serialize session changes with password updates. Refuse stale credentials.
func (s Service) locked(ctx context.Context, u *data.User, fn func(data.Models) error) error {
	return s.Models.Transaction(ctx, func(tx data.Models) error {
		var version int
		err := tx.Users.DB.QueryRowContext(ctx, "SELECT version FROM users WHERE id=$1 FOR UPDATE", u.ID).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) || err == nil && version != u.Version {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s Service) Login(ctx context.Context, u *data.User, code string) (*data.Credentials, error) {
	var pair *data.Credentials
	err := s.locked(ctx, u, func(tx data.Models) error {
		var secret []byte
		var last int64
		err := tx.Users.DB.QueryRowContext(ctx, "SELECT secret,last_step FROM authenticators WHERE user_id=$1 AND enabled", u.ID).Scan(&secret, &last)
		if err == nil {
			step, err := s.verify(u.ID, secret, code)
			if err != nil {
				return err
			}
			if step <= last {
				return ErrInvalid
			}
			if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE authenticators SET last_step=$2 WHERE user_id=$1", u.ID, step); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		pair, err = tx.Tokens.Issue(ctx, u.ID)
		return err
	})
	return pair, err
}

func (s Service) Rotate(ctx context.Context, plain string) (*data.Credentials, error) {
	u, err := s.Models.Users.GetForToken(ctx, data.ScopeRefresh, plain)
	if err != nil {
		return nil, err
	}
	var pair *data.Credentials
	err = s.locked(ctx, u, func(tx data.Models) error {
		id, err := tx.Tokens.SessionID(ctx, u.ID, data.ScopeRefresh, plain)
		if err != nil {
			return err
		}
		if err = tx.Tokens.Revoke(ctx, u.ID, id); err != nil {
			return err
		}
		pair, err = tx.Tokens.Issue(ctx, u.ID)
		return err
	})
	return pair, err
}

func (s Service) vault() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func (s Service) Enroll(ctx context.Context, u *data.User) (string, error) {
	vault, err := s.vault()
	if err != nil {
		return "", err
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "CoreGoApi", AccountName: u.Email})
	if err != nil {
		return "", err
	}
	encrypted := vault.Seal(nil, nil, []byte(key.Secret()), []byte(strconv.FormatInt(u.ID, 10)))
	err = s.locked(ctx, u, func(tx data.Models) error {
		result, err := tx.Users.DB.ExecContext(ctx, `INSERT INTO authenticators(user_id,secret) VALUES ($1,$2)
 ON CONFLICT(user_id) DO UPDATE SET secret=EXCLUDED.secret WHERE NOT authenticators.enabled`, u.ID, encrypted)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if n == 0 {
			return data.ErrEditConflict
		}
		return err
	})
	return key.URL(), err
}
func (s Service) verify(id int64, secret []byte, code string) (int64, error) {
	vault, err := s.vault()
	if err != nil {
		return 0, err
	}
	plain, err := vault.Open(nil, nil, secret, []byte(strconv.FormatInt(id, 10)))
	if err != nil {
		return 0, err
	}
	now := time.Now()
	valid, err := totp.ValidateCustom(code, string(plain), now, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil || !valid {
		return 0, ErrInvalid
	}
	return now.Unix() / 30, nil
}
func (s Service) SetMFA(ctx context.Context, u *data.User, code string, enable bool) error {
	return s.locked(ctx, u, func(tx data.Models) error {
		var secret []byte
		var last int64
		err := tx.Users.DB.QueryRowContext(ctx, "SELECT secret,last_step FROM authenticators WHERE user_id=$1 AND enabled<>$2", u.ID, enable).Scan(&secret, &last)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		step, err := s.verify(u.ID, secret, code)
		if err != nil {
			return err
		}
		if step <= last {
			return ErrInvalid
		}
		if enable {
			_, err = tx.Users.DB.ExecContext(ctx, "UPDATE authenticators SET enabled=true,last_step=$2 WHERE user_id=$1", u.ID, step)
		} else {
			_, err = tx.Users.DB.ExecContext(ctx, "DELETE FROM authenticators WHERE user_id=$1", u.ID)
		}
		if err != nil {
			return err
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE users SET version=version+1 WHERE id=$1", u.ID); err != nil {
			return err
		}
		return tx.Tokens.RevokeAll(ctx, u.ID)
	})
}
