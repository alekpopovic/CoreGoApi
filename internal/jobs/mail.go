package jobs

import (
	"context"
	"database/sql"
	"errors"
	"go.opentelemetry.io/otel"
	"log/slog"
	"time"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/storage"
)

type Sender interface {
	Send(string, string, any) error
}

func Enqueue(ctx context.Context, db data.DBTX, email, kind string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO mail_jobs(user_id,user_version,kind)
 SELECT id,version,$2 FROM users WHERE email=$1 AND activated=($2='password-reset')
 ON CONFLICT DO NOTHING`, email, kind)
	return err
}

type Worker struct {
	AuditDays   int
	SkipCleanup bool
	Models      data.Models
	Sender      Sender
	Logger      *slog.Logger
}

func (w Worker) Run(ctx context.Context) {
	poll := time.NewTicker(time.Second)
	cleanup := time.NewTicker(time.Hour)
	defer poll.Stop()
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-cleanup.C:
			if w.SkipCleanup {
				continue
			}
			w.cleanupFiles(ctx)
			if w.AuditDays > 0 {
				if _, err := w.Models.DB.ExecContext(ctx, "DELETE FROM audit_events WHERE id IN (SELECT id FROM audit_events WHERE created_at<now()-$1::int*interval '1 day' ORDER BY created_at LIMIT 10000)", w.AuditDays); err != nil {
					w.Logger.Error("audit cleanup failed")
				}
			}
			_, _ = w.Models.DB.ExecContext(ctx, "DELETE FROM exports WHERE expires<=now(); DELETE FROM invitations WHERE expiry<=now(); DELETE FROM email_changes WHERE expires<=now(); DELETE FROM trusted_devices WHERE expires<=now(); DELETE FROM ceremonies WHERE expires<=now(); DELETE FROM api_keys WHERE expires<=now(); DELETE FROM movie_requests WHERE created_at<now()-interval '1 day'; DELETE FROM oauth_states WHERE expiry<=now(); DELETE FROM refresh_history WHERE deadline<=now(); DELETE FROM login_attempts WHERE started<now()-interval '1 day'")
			if _, err := w.Models.DB.ExecContext(ctx, "DELETE FROM tokens WHERE expiry<=now()"); err != nil {
				w.Logger.Error("token cleanup failed")
			}
		case <-poll.C:
			if e := w.Models.BuildExport(ctx); e != nil && ctx.Err() == nil {
				w.Logger.Error("export failed")
			}
			for range 16 {
				if ctx.Err() != nil || !w.DeliverNotice(ctx) {
					break
				}
			}
			for i := 0; i < 20 && ctx.Err() == nil; i++ {
				found, err := w.Deliver(ctx)
				if err != nil {
					w.Logger.Error("mail job failed")
					break
				}
				if !found {
					break
				}
			}
		}
	}
}

// Lease a job and create its token atomically. SMTP runs outside the transaction.
// A crashed worker leaves a lease that another instance can reclaim.
func (w Worker) Deliver(ctx context.Context) (bool, error) {
	ctx, span := otel.Tracer("coregoapi/jobs").Start(ctx, "jobs.Deliver")
	defer span.End()
	var id, uid int64
	var email, kind, template string
	var values map[string]any
	var attempt int
	err := w.Models.Transaction(ctx, func(tx data.Models) error {
		var current bool
		err := tx.Users.DB.QueryRowContext(ctx, `SELECT j.id,u.id,coalesce(j.destination,u.email),j.kind,j.attempts+1,
 (u.version=j.user_version AND u.activated=(j.kind IN ('password-reset','email-change')))
 FROM mail_jobs j JOIN users u ON u.id=j.user_id
 WHERE failed_at IS NULL AND due<=now() ORDER BY priority DESC,due,j.id LIMIT 1 FOR UPDATE OF u,j SKIP LOCKED`).Scan(&id, &uid, &email, &kind, &attempt, &current)
		if err != nil {
			return err
		}
		if !current || attempt > 5 {
			if attempt > 5 {
				w.Logger.Error("mail attempts exhausted", "job_id", id)
				_, err = tx.Users.DB.ExecContext(ctx, "UPDATE mail_jobs SET failed_at=now() WHERE id=$1", id)
				return err
			}
			_, err = tx.Users.DB.ExecContext(ctx, "DELETE FROM mail_jobs WHERE id=$1", id)
			return err
		}
		_, err = tx.Users.DB.ExecContext(ctx, "UPDATE mail_jobs SET attempts=$2,due=now()+interval '2 minutes' * power(2,$2::int-1) WHERE id=$1", id, attempt)
		if err != nil {
			return err
		}
		scope, key, ttl := data.ScopeActivation, "activationToken", 72*time.Hour
		template = "token_activation.tmpl"
		switch kind {
		case "email-change":
			template = "change.tmpl"
			code, e := tx.Users.ChangeCode(ctx, uid, email)
			if e != nil {
				return e
			}
			values = map[string]any{"Token": code}
			return nil
		case "welcome":
			template = "user_welcome.tmpl"
		case data.ScopePasswordReset:
			scope, key, ttl = data.ScopePasswordReset, "passwordResetToken", 45*time.Minute
			template = "token_password_reset.tmpl"
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "DELETE FROM tokens WHERE hash=(SELECT token_hash FROM mail_jobs WHERE id=$1)", id); err != nil {
			return err
		}
		token, err := tx.Tokens.New(ctx, uid, ttl, scope)
		if err != nil {
			return err
		}
		if _, err = tx.Users.DB.ExecContext(ctx, "UPDATE mail_jobs SET token_hash=$2 WHERE id=$1", id, token.Hash); err != nil {
			return err
		}
		values = map[string]any{"userID": uid, key: token.Plaintext}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil || values == nil {
		return true, err
	}
	if err = w.Sender.Send(email, template, values); err != nil {
		return true, err
	}
	_, err = w.Models.DB.ExecContext(ctx, "DELETE FROM mail_jobs WHERE id=$1 AND attempts=$2", id, attempt)
	return true, err
}

func (w Worker) cleanupFiles(ctx context.Context) {
	for range 1000 {
		var id string
		var remote bool
		if err := w.Models.DB.QueryRowContext(ctx, "SELECT id,remote FROM files WHERE owner IS NULL OR expires<=now() LIMIT 1").Scan(&id, &remote); err != nil {
			return
		}
		if remote && storage.Delete(ctx, id) != nil {
			w.Logger.Error("object removal failed")
			return
		}
		if _, err := w.Models.DB.ExecContext(ctx, "DELETE FROM files WHERE id=$1", id); err != nil {
			return
		}
	}
}
