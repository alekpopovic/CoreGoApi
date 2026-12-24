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
	Brand         string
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
		if err := s.checkFactor(ctx, tx, u, code); err != nil {
			return err
		}
		var err error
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
		deadline, err := tx.Tokens.RefreshDeadline(ctx, hash[:])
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
		return tx.Tokens.RecordRotation(ctx, hash[:], u.ID, id, pair.SessionID, deadline)
	})
	if errors.Is(err, data.ErrRecordNotFound) {
		s.replay(ctx, hash[:])
	}
	return pair, err
}
func (s Service) replay(ctx context.Context, hash []byte) {
	_ = s.Models.Tokens.RevokeReplay(context.WithoutCancel(ctx), hash)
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
	issuer := s.Brand
	if issuer == "" {
		issuer = "CoreGoApi"
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: issuer, AccountName: u.Email})
	if err != nil {
		return "", err
	}
	encrypted := vault.Seal(nil, nil, []byte(key.Secret()), []byte(strconv.FormatInt(u.ID, 10)))
	err = s.locked(ctx, u, func(tx data.Models) error {
		return tx.Users.EnrollAuthenticator(ctx, u.ID, encrypted)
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
		secret, last, err := tx.Users.Authenticator(ctx, u.ID, !enable)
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
		if enable && len(output) > 0 {
			for range 8 {
				c := rand.Text()
				hash := sha256.Sum256([]byte(c))
				if err = tx.Users.AddRecovery(ctx, u.ID, hash[:]); err != nil {
					return err
				}
				*output[0] = append(*output[0], c)
			}
		}
		if err = tx.Users.SetAuthenticator(ctx, u.ID, step, enable); err != nil {
			return err
		}
		return tx.Tokens.RevokeAll(ctx, u.ID)
	})
}

// Reconfirm consumes a fresh factor without issuing another session.
func (s Service) Reconfirm(ctx context.Context, u *data.User, code string) error {
	return s.locked(ctx, u, func(tx data.Models) error { return s.checkFactor(ctx, tx, u, code) })
}
func (s Service) checkFactor(ctx context.Context, tx data.Models, u *data.User, code string) error {
	secret, last, err := tx.Users.Authenticator(ctx, u.ID, true)
	if err == nil {
		if len(code) > 10 {
			hash := sha256.Sum256([]byte(code))
			err = tx.Users.ConsumeRecovery(ctx, u.ID, hash[:])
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
			if err = tx.Users.AcceptStep(ctx, u.ID, step); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}
