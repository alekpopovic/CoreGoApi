package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"

	"api.codepop.co.rs/internal/validator"
)

var (
	ErrDuplicateEmail = errors.New("duplicate email")
	AnonymousUser     = &User{}
)

type UserModel struct {
	DB DBTX
}

type User struct {
	Permissions Permissions `json:"-"`
	ID          int64       `json:"id"`
	CreatedAt   time.Time   `json:"created_at"`
	Name        string      `json:"name"`
	Email       string      `json:"email"`
	Password    password    `json:"-"`
	Activated   bool        `json:"activated"`
	Version     int         `json:"-"`
}

type password struct {
	hash []byte
}

func (u *User) IsAnonymous() bool {
	return u == AnonymousUser
}

func (p *password) Set(plaintextPassword string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(plaintextPassword), 12)
	if err != nil {
		return err
	}

	p.hash = hash

	return nil
}

func (p *password) Matches(plaintextPassword string) (bool, error) {
	err := bcrypt.CompareHashAndPassword(p.hash, []byte(plaintextPassword))
	if err != nil {
		switch {
		case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
			return false, nil
		default:
			return false, err
		}
	}

	return true, nil
}

func ValidateEmail(v *validator.Validator, email string) {
	v.Check(email != "", "email", "must be provided")
	v.Check(validator.Matches(email, validator.EmailRX), "email", "must be a valid email address")
}

func ValidatePasswordPlaintext(v *validator.Validator, password string) {
	v.Check(password != "", "password", "must be provided")
	v.Check(len(password) >= 8, "password", "must be at least 8 bytes long")
	v.Check(len(password) <= 72, "password", "must not be more than 72 bytes long")
}

func ValidateProfile(v *validator.Validator, user *User) {
	v.Check(user.Name != "", "name", "must be provided")
	v.Check(len(user.Name) <= 500, "name", "must not be more than 500 bytes long")

	ValidateEmail(v, user.Email)
}

func ValidateUser(v *validator.Validator, user *User) {
	ValidateProfile(v, user)
	if user.Password.hash == nil {
		panic("missing password hash for user")
	}
}

func (m UserModel) Insert(ctx context.Context, user *User) error {
	query := `
        INSERT INTO users (name, email, password_hash, activated) 
        VALUES ($1, $2, $3, $4)
        RETURNING id, created_at, version`

	args := []any{user.Name, user.Email, user.Password.hash, user.Activated}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	err := m.DB.QueryRowContext(ctx, query, args...).Scan(&user.ID, &user.CreatedAt, &user.Version)
	if err != nil {
		switch {
		case duplicateEmail(err):
			return ErrDuplicateEmail
		default:
			return err
		}
	}

	return nil
}

func (m UserModel) GetByEmail(ctx context.Context, email string) (*User, error) {
	query := `
        SELECT id, created_at, name, email, password_hash, activated, version
        FROM users
        WHERE email = $1 AND deleted_at IS NULL AND (suspended_until IS NULL OR suspended_until<=now())`

	var user User

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	err := m.DB.QueryRowContext(ctx, query, email).Scan(
		&user.ID,
		&user.CreatedAt,
		&user.Name,
		&user.Email,
		&user.Password.hash,
		&user.Activated,
		&user.Version,
	)

	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrRecordNotFound
		default:
			return nil, err
		}
	}

	return &user, nil
}

func (m UserModel) Update(ctx context.Context, user *User) error {
	query := `
        UPDATE users 
        SET name = $1, email = $2, password_hash = $3, activated = $4, version = version + 1
        WHERE id = $5 AND version = $6
        RETURNING version`

	args := []any{
		user.Name,
		user.Email,
		user.Password.hash,
		user.Activated,
		user.ID,
		user.Version,
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	err := m.DB.QueryRowContext(ctx, query, args...).Scan(&user.Version)
	if err != nil {
		switch {
		case duplicateEmail(err):
			return ErrDuplicateEmail
		case errors.Is(err, sql.ErrNoRows):
			return ErrEditConflict
		default:
			return err
		}
	}

	return nil
}

func (m UserModel) GetForToken(ctx context.Context, tokenScope, tokenPlaintext string) (*User, error) {
	tokenHash := sha256.Sum256([]byte(tokenPlaintext))

	query := `
        SELECT users.id, users.created_at, users.name, users.email, users.password_hash, users.activated, users.version,
        ARRAY(SELECT p.code FROM users_permissions up JOIN permissions p ON p.id=up.permission_id
              WHERE up.user_id=users.id UNION
 SELECT p.code FROM user_roles ur JOIN role_permissions rp USING(role) JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=users.id)
        FROM users
        INNER JOIN tokens
        ON users.id = tokens.user_id
        WHERE tokens.hash = $1
        AND tokens.scope = $2 
        AND tokens.expiry > $3 AND users.deleted_at IS NULL AND (users.suspended_until IS NULL OR users.suspended_until<=now())`

	args := []any{tokenHash[:], tokenScope, time.Now()}

	var user User

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	err := m.DB.QueryRowContext(ctx, query, args...).Scan(
		&user.ID,
		&user.CreatedAt,
		&user.Name,
		&user.Email,
		&user.Password.hash,
		&user.Activated,
		&user.Version,
		pq.Array((*[]string)(&user.Permissions)),
	)
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrRecordNotFound
		default:
			return nil, err
		}
	}

	return &user, nil
}

func duplicateEmail(err error) bool {
	var e *pq.Error
	return errors.As(err, &e) && e.Code == "23505" && e.Constraint == "users_email_key"
}

// Lock serializes session changes with account updates in a transaction.
func (m UserModel) Lock(ctx context.Context, u *User) error {
	var version int
	err := m.DB.QueryRowContext(ctx, "SELECT version FROM users WHERE id=$1 FOR UPDATE", u.ID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) || err == nil && version != u.Version {
		return ErrEditConflict
	}
	return err
}

// Lock in the same order as checkout. Check commitments in a fresh statement after both locks.
func (m Models) DeleteAccount(ctx context.Context, u *User) error {
	return m.Transaction(ctx, func(tx Models) error {
		if err := tx.Users.Lock(ctx, u); err != nil {
			return err
		}
		if err := tx.checkDeletion(ctx, u.ID); err != nil {
			return err
		}
		return tx.Users.deleteAccount(ctx, u)
	})
}
func (m UserModel) deleteAccount(ctx context.Context, u *User) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := m.DB.ExecContext(ctx, `DELETE FROM users WHERE id=$1 AND version=$2`, u.ID, u.Version)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrEditConflict
	}
	return err
}

// checkDeletion runs inside a transaction that already holds the account row lock.
// A new statement after the billing lock observes completed concurrent updates.
func (m Models) checkDeletion(ctx context.Context, id int64) error {
	if _, err := m.Users.DB.ExecContext(ctx, "SELECT user_id FROM billing_accounts WHERE user_id=$1 FOR UPDATE", id); err != nil {
		return err
	}
	var allowed bool
	if err := m.Users.DB.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT FROM organizations WHERE owner_id=$1)
 AND NOT EXISTS (SELECT FROM subscriptions WHERE user_id=$1 AND status<>'canceled')
 AND NOT EXISTS (SELECT FROM billing_accounts WHERE user_id=$1 AND reserved_until>now())
 AND NOT EXISTS (SELECT FROM refund_requests r JOIN payments p ON p.id=r.payment JOIN billing_accounts b USING(reference)
 WHERE b.user_id=$1 AND r.state IN ('submitted','pending_approval'))`, id).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrEditConflict
	}
	return nil
}
