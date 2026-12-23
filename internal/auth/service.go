package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"api.codepop.co.rs/internal/data"
)

var ErrInvalid = errors.New("invalid credentials")

type Service struct {
	Models        data.Models
	Key, Previous []byte
	now           func() time.Time
}

// Serialize session changes with password updates. Refuse stale credentials.
func (s Service) locked(ctx context.Context, u *data.User, fn func(data.Models) error) error {
	return s.Models.Transaction(ctx, func(tx data.Models) error {
		err := tx.Users.Lock(ctx, u)
		if errors.Is(err, data.ErrEditConflict) {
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
			if len(code) > 10 {
				hash := sha256.Sum256([]byte(code))
				var used int
				err = tx.Users.DB.QueryRowContext(ctx, "DELETE FROM recovery_codes WHERE user_id=$1 AND hash=$2 RETURNING 1", u.ID, hash[:]).Scan(&used)
				if errors.Is(err, sql.ErrNoRows) {
					return ErrInvalid
				}
				if err != nil {
					return err
				}
			} else {
				step, err := s.verify(ctx, tx, u.ID, secret, code)
				if err != nil {
					return err
				}
				if step <= last {
					return ErrInvalid
				}
				if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE authenticators SET last_step=$2 WHERE user_id=$1", u.ID, step); err != nil {
					return err
				}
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
	hash := sha256.Sum256([]byte(plain))
	u, err := s.Models.Users.GetForToken(ctx, data.ScopeRefresh, plain)
	if errors.Is(err, data.ErrRecordNotFound) {
		s.replay(ctx, hash[:])
	}
	if err != nil {
		return nil, err
	}
	var pair *data.Credentials
	err = s.locked(ctx, u, func(tx data.Models) error {
		id, err := tx.Tokens.SessionID(ctx, u.ID, data.ScopeRefresh, plain)
		if err != nil {
			return err
		}
		var deadline time.Time
		err = tx.Users.DB.QueryRowContext(ctx, "SELECT deadline FROM tokens WHERE hash=$1 AND deadline>now()", hash[:]).Scan(&deadline)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if err = tx.Tokens.Revoke(ctx, u.ID, id); err != nil {
			return err
		}
		pair, err = tx.Tokens.Issue(ctx, u.ID)
		if err != nil {
			return err
		}
		if pair.Access.Expiry.After(deadline) {
			pair.Access.Expiry = deadline
		}
		if pair.Refresh.Expiry.After(deadline) {
			pair.Refresh.Expiry = deadline
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE tokens SET deadline=$1,expiry=least(expiry,$1) WHERE session_id=$2", deadline, pair.SessionID); err != nil {
			return err
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE refresh_history SET session_id=$1 WHERE session_id=$2", pair.SessionID, id); err != nil {
			return err
		}
		_, err = tx.Users.DB.ExecContext(ctx, "INSERT INTO refresh_history VALUES($1,$2,$3,$4)", hash[:], u.ID, pair.SessionID, deadline)
		return err
	})
	if errors.Is(err, data.ErrRecordNotFound) {
		s.replay(ctx, hash[:])
	}
	return pair, err
}
func (s Service) replay(ctx context.Context, hash []byte) {
	_, _ = s.Models.DB.ExecContext(ctx, `DELETE FROM tokens WHERE session_id IN (SELECT session_id FROM refresh_history WHERE hash=$1 AND deadline>now())`, hash)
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

func (s Service) verify(ctx context.Context, tx data.Models, id int64, secret []byte, code string) (int64, error) {
	vault, err := s.vault()
	if err != nil {
		return 0, err
	}
	aad := []byte(strconv.FormatInt(id, 10))
	plain, err := vault.Open(nil, nil, secret, aad)
	rotated := false
	if err != nil && len(s.Previous) > 0 {
		previous, e := (Service{Key: s.Previous}).vault()
		if e != nil {
			return 0, e
		}
		plain, err = previous.Open(nil, nil, secret, aad)
		rotated = true
	}
	if err != nil {
		return 0, err
	}
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	valid, err := totp.ValidateCustom(code, string(plain), now, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil || !valid {
		return 0, ErrInvalid
	}
	if rotated {
		if err = tx.ReplaceAuthenticator(ctx, id, vault.Seal(nil, nil, plain, aad)); err != nil {
			return 0, err
		}
	}
	return now.Unix() / 30, nil
}

func (s Service) SetMFA(ctx context.Context, u *data.User, code string, enable bool, output ...*[]string) error {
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
		step, err := s.verify(ctx, tx, u.ID, secret, code)
		if err != nil {
			return err
		}
		if step <= last {
			return ErrInvalid
		}
		if enable {
			if len(output) > 0 {
				for range 8 {
					c := rand.Text()
					hash := sha256.Sum256([]byte(c))
					if _, err = tx.Users.DB.ExecContext(ctx, "INSERT INTO recovery_codes VALUES ($1,$2)", u.ID, hash[:]); err != nil {
						return err
					}
					*output[0] = append(*output[0], c)
				}
			}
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
