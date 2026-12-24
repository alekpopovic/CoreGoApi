package jobs

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/database"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type deliveryRecorder struct{ sent chan string }

func (s deliveryRecorder) Send(_, template string, _ any) error { s.sent <- template; return nil }
func (s deliveryRecorder) SendContext(ctx context.Context, email, template string, body any) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	return s.Send(email, template, body)
}

func TestWorkerLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_WORKER_DSN")
	if dsn == "" {
		t.Skip("make test-integration")
	}
	var cfg config.Config
	cfg.DB.DSN = dsn
	cfg.Home = "../.."
	cfg.DB.MaxIdleTime = "30s"
	cfg.DB.MaxIdleConns = 2
	for _, action := range []string{"up", "up", "down", "up"} {
		if e := database.Migrate(cfg, action); e != nil {
			t.Fatal(action, e)
		}
	}
	if database.Migrate(cfg, "invalid") == nil {
		t.Fatal("invalid direction accepted")
	}
	db, e := database.Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = db.Close() }()
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	sender := deliveryRecorder{make(chan string, 5)}
	endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-CoreGo-Signature") == "" {
			t.Error("unsigned request")
		}
		if r.URL.Path == "/reject" {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(204)
	}))
	defer endpoint.Close()
	worker := Worker{Models: data.NewModels(db), Sender: sender, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), transport: endpoint.Client().Transport}
	const email = "queue-worker@example.org"
	var id int64
	if e = db.QueryRowContext(ctx, `INSERT INTO users(name,email,password_hash,activated,settings) VALUES('Worker',$1,'fixture',true,'{"locale":"sr"}') RETURNING id`, email).Scan(&id); e != nil {
		t.Fatal(e)
	}
	exec("INSERT INTO notification_prefs(user_id,email,webhook) VALUES($1,true,true)", id)
	t.Setenv("GO_API_USER_WEBHOOKS", fmt.Sprintf(`{"%d":{"url":"%s","secret":"01234567890123456789012345678901"}}`, id, endpoint.URL))
	t.Setenv("NOTIFICATION_WEBHOOK", endpoint.URL+"/reject")
	t.Setenv("NOTIFICATION_SIGNING_SECRET", "fixture")
	var notice int64
	if e = db.QueryRowContext(ctx, "INSERT INTO notices(user_id,message) VALUES($1,'fixture') RETURNING id", id).Scan(&notice); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		channel  string
		attempts int
		reason   string
	}{{"email", 0, ""}, {"integration", 0, ""}, {"push", 4, "invalid destination"}, {"webhook", 4, "provider rejected request"}, {"email", 5, "attempts exhausted"}} {
		var delivery int64
		if e = db.QueryRowContext(ctx, "INSERT INTO deliveries(notice_id,channel,attempts) VALUES($1,$2,$3) RETURNING id", notice, tc.channel, tc.attempts).Scan(&delivery); e != nil {
			t.Fatal(e)
		}
		if !worker.DeliverNotice(ctx) {
			t.Fatal("skipped notice")
		}
		var reason string
		var sent, failed bool
		if e = db.QueryRowContext(ctx, "SELECT coalesce(last_error,''),sent IS NOT NULL,failed_at IS NOT NULL FROM deliveries WHERE id=$1", delivery).Scan(&reason, &sent, &failed); e != nil || reason != tc.reason || sent != (tc.reason == "") || failed == sent {
			t.Error(tc.channel, reason, e)
		}
	}
	if len(sender.sent) != 1 || <-sender.sent != "sr_notice.tmpl" {
		t.Fatal("localized message")
	}
	exec("UPDATE notification_prefs SET webhook=false WHERE user_id=$1", id)
	exec("INSERT INTO deliveries(notice_id,channel) VALUES($1,'integration')", notice)
	if !worker.DeliverNotice(ctx) || worker.DeliverNotice(ctx) {
		t.Fatal("opt-out did not complete")
	}
	if e = Enqueue(ctx, db, email, data.ScopePasswordReset); e != nil {
		t.Fatal(e)
	}
	exec("UPDATE mail_jobs SET attempts=5 WHERE user_id=$1", id)
	if claimed, e := worker.Deliver(ctx); !claimed || e != nil {
		t.Fatal("exhausted job", e)
	}
	var jobID int64
	if e = db.QueryRowContext(ctx, "SELECT id FROM mail_jobs WHERE failed_at IS NOT NULL").Scan(&jobID); e != nil {
		t.Fatal(e)
	}
	if _, e = worker.Models.RetryMail(ctx, jobID); e != nil {
		t.Fatal(e)
	}
	exec("INSERT INTO files(id,public,mime,remote) VALUES('expired',false,'application/pdf',false)")
	worker.cleanup(ctx)
	if _, _, e = worker.Models.NextExpiredFile(ctx); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal("orphan not removed", e)
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(run) }()
	select {
	case template := <-sender.sent:
		if template != "sr_token_password_reset.tmpl" {
			t.Error("localized reset")
		}
	case <-time.After(5 * time.Second):
		t.Error("worker not polling")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker failed to stop")
	}
	if claimed, e := worker.Deliver(ctx); claimed || e != nil {
		t.Error("delivery not acknowledged", e)
	}
}
