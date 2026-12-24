package server

import (
	"api.codepop.co.rs/internal/billing"
	"testing"
)

func TestPaddleInboxRetry(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	good, e := f.models.SaveEvent(ctx, "retry_good", "test", []byte(`{"event_type":"noop"}`))
	if e != nil {
		t.Fatal(e)
	}
	bad, e := f.models.SaveEvent(ctx, "retry_bad", "test", []byte(`{"event_type":"subscription.created","data":{"custom_data":{"corego_ref":"missing"}}}`))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.models.DB.ExecContext(ctx, "UPDATE paddle_inbox SET retry_at=now() WHERE id IN($1,$2)", good, bad); e != nil {
		t.Fatal(e)
	}
	svc := billing.Service{Models: f.models}
	for range 2 {
		svc.RetryEvents(ctx, f.logger)
	}
	if b, e := f.models.PendingEvent(ctx, good); e != nil || b != nil {
		t.Fatal("unprocessed event")
	}
	var retry bool
	if e = f.models.DB.QueryRowContext(ctx, "SELECT attempts=1 AND retry_at>now() AND processed_at IS NULL FROM paddle_inbox WHERE id=$1", bad).Scan(&retry); e != nil || !retry {
		t.Fatal("missing backoff", e)
	}
}
