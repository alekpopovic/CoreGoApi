package data

import (
	"context"
	"time"
)

func EnqueueMail(ctx context.Context, db DBTX, email, kind string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := db.ExecContext(ctx, `INSERT INTO mail_jobs(user_id,user_version,kind)
 SELECT id,version,$2 FROM users WHERE email=$1 AND activated=($2='password-reset')
 ON CONFLICT DO NOTHING`, email, kind)
	return err
}

type MailJob struct {
	ID, UserID          int64
	Email, Kind, Locale string
	Attempt             int
	Current             bool
}

// ClaimMail runs inside the token creation transaction and locks both rows.
func (m Models) ClaimMail(ctx context.Context) (j MailJob, err error) {
	db := m.Users.DB
	err = db.QueryRowContext(ctx, `SELECT j.id,u.id,coalesce(j.destination,u.email),j.kind,j.attempts+1,coalesce(u.settings->>'locale',''),
 (u.version=j.user_version AND u.activated=(j.kind IN ('password-reset','email-change')))
 FROM mail_jobs j JOIN users u ON u.id=j.user_id
 WHERE failed_at IS NULL AND due<=now() ORDER BY priority DESC,due,j.id LIMIT 1 FOR UPDATE OF u,j SKIP LOCKED`).Scan(&j.ID, &j.UserID, &j.Email, &j.Kind, &j.Attempt, &j.Locale, &j.Current)
	if err != nil {
		return
	}
	switch {
	case j.Attempt > 5:
		_, err = db.ExecContext(ctx, "UPDATE mail_jobs SET failed_at=now() WHERE id=$1", j.ID)
	case !j.Current:
		_, err = db.ExecContext(ctx, "DELETE FROM mail_jobs WHERE id=$1", j.ID)
	default:
		_, err = db.ExecContext(ctx, "UPDATE mail_jobs SET attempts=$2,due=now()+interval '2 minutes' * power(2,$2::int-1)*(1+random()*0.2) WHERE id=$1", j.ID, j.Attempt)
	}
	return
}

func (m Models) MailToken(ctx context.Context, j MailJob, ttl time.Duration, scope string) (*Token, error) {
	if _, err := m.Users.DB.ExecContext(ctx, "DELETE FROM tokens WHERE hash=(SELECT token_hash FROM mail_jobs WHERE id=$1)", j.ID); err != nil {
		return nil, err
	}
	token, err := m.Tokens.New(ctx, j.UserID, ttl, scope)
	if err != nil {
		return nil, err
	}
	_, err = m.Users.DB.ExecContext(ctx, "UPDATE mail_jobs SET token_hash=$2 WHERE id=$1", j.ID, token.Hash)
	return token, err
}

func (m Models) AcknowledgeMail(ctx context.Context, j MailJob) error {
	_, err := m.DB.ExecContext(ctx, "DELETE FROM mail_jobs WHERE id=$1 AND attempts=$2", j.ID, j.Attempt)
	return err
}

func (m Models) NextExpiredFile(ctx context.Context) (id string, remote bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, "SELECT id,remote FROM files WHERE owner IS NULL OR expires<=now() LIMIT 1").Scan(&id, &remote)
	return
}

func (m Models) DeleteExpiredFile(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := m.DB.ExecContext(ctx, "DELETE FROM files WHERE id=$1 AND (owner IS NULL OR expires<=now())", id)
	return err
}

type NoticeDelivery struct {
	ID, UserID                             int64
	Channel, Message, Email, Locale, Event string
	Push                                   []byte
	EmailEnabled, WebhookEnabled           bool
	Attempt                                int
}

func (m Models) ClaimNotice(ctx context.Context) (d NoticeDelivery, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, `WITH job AS (
 UPDATE deliveries SET due=now()+interval '2 minutes'*power(2,attempts)*(1+random()*0.2),attempts=attempts+1
 WHERE id=(SELECT id FROM deliveries WHERE sent IS NULL AND failed_at IS NULL AND due<=now() ORDER BY due,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING *)
 SELECT j.attempts,j.id,n.user_id,j.channel,n.event,n.message,u.email,p.push,coalesce(p.email,true),coalesce(u.settings->>'locale',''),coalesce(p.webhook,false) FROM job j JOIN notices n ON n.id=j.notice_id JOIN users u ON u.id=n.user_id LEFT JOIN notification_prefs p ON p.user_id=u.id`).Scan(&d.Attempt, &d.ID, &d.UserID, &d.Channel, &d.Event, &d.Message, &d.Email, &d.Push, &d.EmailEnabled, &d.Locale, &d.WebhookEnabled)
	return
}

func (m Models) FinishNotice(ctx context.Context, d NoticeDelivery, reason string) error {
	_, err := m.DB.ExecContext(ctx, `UPDATE deliveries SET last_error=NULLIF($3,''),sent=CASE WHEN $3='' THEN now() END,
failed_at=CASE WHEN $3<>'' AND attempts>=5 THEN now() END WHERE id=$1 AND attempts=$2 AND sent IS NULL`, d.ID, d.Attempt, reason)
	return err
}
