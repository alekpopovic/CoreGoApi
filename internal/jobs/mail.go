package jobs

import (
	"context"
	"database/sql"
	"errors"
	"go.opentelemetry.io/otel"
	"log/slog"
	"net/http"
	"time"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/storage"
)

type Sender interface {
	Send(string, string, any) error
}

func (w Worker) send(ctx context.Context, recipient, template string, values any) error {
	if sender, ok := w.Sender.(interface {
		SendContext(context.Context, string, string, any) error
	}); ok {
		return sender.SendContext(ctx, recipient, template, values)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return w.Sender.Send(recipient, template, values)
}

func Enqueue(ctx context.Context, db data.DBTX, email, kind string) error {
	return data.EnqueueMail(ctx, db, email, kind)
}

type Worker struct {
	transport   http.RoundTripper
	AuditDays   int
	SkipCleanup bool
	Models      data.Models
	Sender      Sender
	Logger      *slog.Logger
}

func (w Worker) Run(ctx context.Context) {
	poll := time.NewTicker(time.Second)
	cleanup := time.NewTicker(time.Hour)
	reminders := time.NewTicker(time.Minute)
	defer reminders.Stop()
	defer poll.Stop()
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reminders.C:
			if !w.SkipCleanup && w.Models.QueueReminders(ctx) != nil && ctx.Err() == nil {
				w.Logger.Error("billing reminder scheduling failed")
			}
		case <-cleanup.C:
			if w.SkipCleanup {
				continue
			}
			w.cleanup(ctx)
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
	var job data.MailJob
	var template string
	var values map[string]any
	err := w.Models.Transaction(ctx, func(tx data.Models) error {
		var err error
		job, err = tx.ClaimMail(ctx)
		if err != nil {
			return err
		}
		if job.Attempt > 5 {
			w.Logger.Error("mail attempts exhausted", "job_id", job.ID)
			return nil
		}
		if !job.Current {
			return nil
		}
		scope, key, ttl := data.ScopeActivation, "activationToken", 72*time.Hour
		template = "token_activation.tmpl"
		switch job.Kind {
		case "email-change":
			template = "change.tmpl"
			code, e := tx.Users.ChangeCode(ctx, job.UserID, job.Email)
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
		token, err := tx.MailToken(ctx, job, ttl, scope)
		if err != nil {
			return err
		}
		values = map[string]any{"userID": job.UserID, key: token.Plaintext}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil || values == nil {
		return true, err
	}
	if job.Locale == "sr" {
		template = "sr_" + template
	}
	if err = w.send(ctx, job.Email, template, values); err != nil {
		return true, err
	}
	// Record successful delivery even if shutdown started while SMTP was in flight.
	ack, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	err = w.Models.AcknowledgeMail(ack, job)
	return true, err
}

func (w Worker) cleanupFiles(ctx context.Context) {
	for range 1000 {
		id, remote, err := w.Models.NextExpiredFile(ctx)
		if err != nil {
			return
		}
		if remote && storage.Delete(ctx, id) != nil {
			w.Logger.Error("object removal failed")
			return
		}
		if err := w.Models.DeleteExpiredFile(ctx, id); err != nil {
			return
		}
	}
}

func (w Worker) cleanup(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	claimed, err := w.Models.Cleanup(ctx, w.AuditDays)
	if err != nil {
		w.Logger.Error("database cleanup failed")
		return
	}
	if claimed {
		if storage.Configured() {
			w.cleanupObjects(ctx)
		}
		w.cleanupFiles(ctx)
	}
}

func (w Worker) cleanupObjects(ctx context.Context) {
	for range 1000 {
		o, err := w.Models.ClaimObject(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return
		}
		if err != nil {
			w.Logger.Error("object claim failed")
			return
		}
		if o.Staging {
			err = storage.DiscardStage(ctx, o.Owner, o.ID)
		} else {
			err = storage.Delete(ctx, o.ID)
		}
		if err != nil || w.Models.ForgetObject(ctx, o.ID, true) != nil {
			w.Logger.Error("orphan cleanup failed")
			return
		}
	}
}
