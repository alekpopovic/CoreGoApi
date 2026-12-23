package mailer

import (
	"context"
	"testing"
)

func TestFailedDelivery(t *testing.T) {
	m := New("127.0.0.1", 0, "", "", "test@example.org")
	if err := m.Send("qa@example.org", "user_welcome.tmpl", map[string]any{"userID": 1, "activationToken": "test"}); err == nil {
		t.Fatal("expected delivery failure after retries")
	}
}

func TestCanceledDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m := New("127.0.0.1", 0, "", "", "test@example.org")
	if err := m.SendContext(ctx, "qa@example.org", "notice.tmpl", map[string]string{"Message": "test"}); err != context.Canceled {
		t.Fatal(err)
	}
}
