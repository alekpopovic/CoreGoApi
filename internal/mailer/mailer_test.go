package mailer

import "testing"

func TestFailedDelivery(t *testing.T) {
	m := New("127.0.0.1", 0, "", "", "test@example.org")
	if err := m.Send("qa@example.org", "user_welcome.tmpl", map[string]any{"userID": 1, "activationToken": "test"}); err == nil {
		t.Fatal("expected delivery failure after retries")
	}
}
