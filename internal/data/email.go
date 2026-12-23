package data

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
)

func (m Models) QueueEmail(ctx context.Context, u *User, email string) error {
	return m.Transaction(ctx, func(tx Models) error {
		if err := tx.Users.Lock(ctx, u); err != nil {
			return err
		}
		db := tx.Users.DB
		if _, err := db.ExecContext(ctx, "DELETE FROM email_changes WHERE user_id=$1", u.ID); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM mail_jobs WHERE user_id=$1 AND kind='email-change'", u.ID); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, "INSERT INTO mail_jobs(user_id,user_version,kind,destination) VALUES($1,$2,'email-change',$3)", u.ID, u.Version, email)
		return err
	})
}
func (m UserModel) ChangeCode(ctx context.Context, id int64, email string) (string, error) {
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	_, err := m.DB.ExecContext(ctx, `INSERT INTO email_changes VALUES($1,$2,$3,now()+interval '15 minutes') ON CONFLICT(user_id) DO UPDATE SET address=$2,hash=$3,expires=excluded.expires`, id, email, hash[:])
	return token, err
}
func (m Models) ConfirmEmail(ctx context.Context, u *User, token string) error {
	hash := sha256.Sum256([]byte(token))
	return m.Transaction(ctx, func(tx Models) error {
		if err := tx.Users.Lock(ctx, u); err != nil {
			return err
		}
		db := tx.Users.DB
		var email string
		err := db.QueryRowContext(ctx, "DELETE FROM email_changes WHERE user_id=$1 AND hash=$2 AND expires>now() RETURNING address", u.ID, hash[:]).Scan(&email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRecordNotFound
		}
		if err != nil {
			return err
		}
		u.Email = email
		if err = tx.Users.Update(ctx, u); err != nil {
			if errors.Is(err, ErrDuplicateEmail) {
				return ErrEditConflict
			}
			return err
		}
		_, err = db.ExecContext(ctx, "DELETE FROM tokens WHERE user_id=$1", u.ID)
		return err
	})
}
