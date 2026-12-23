package mailer

import (
	"context"
	"strings"
	"testing"
)

func TestFailedDelivery(t *testing.T) {
	m := New("127.0.0.1", 0, "", "", "test@example.org", "CoreGoApi")
	if err := m.Send("qa@example.org", "user_welcome.tmpl", map[string]any{"userID": 1, "activationToken": "test"}); err == nil {
		t.Fatal("expected delivery failure after retries")
	}
}

func TestCanceledDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m := New("127.0.0.1", 0, "", "", "test@example.org", "CoreGoApi")
	if err := m.SendContext(ctx, "qa@example.org", "notice.tmpl", map[string]string{"Message": "test"}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestSerbianTemplates(t *testing.T) {
	m := New("127.0.0.1", 0, "", "", "test@example.org", "CoreGoApi")
	for _, name := range []string{"change", "user_welcome", "token_password_reset", "token_activation", "notice"} {
		for _, part := range []string{"subject", "htmlBody", "plainBody"} {
			var b strings.Builder
			if err := m.templates["sr_"+name+".tmpl"].ExecuteTemplate(&b, part, map[string]any{"Message": "Poruka", "Token": "test", "userID": 42, "activationToken": "test", "passwordResetToken": "test"}); err != nil || b.Len() == 0 {
				t.Fatal(part, err)
			}
		}
	}
}

func TestBrandInEverySubject(t *testing.T) {
	m := New("127.0.0.1", 0, "", "", "test@example.org", "Primer Č")
	for file, tmpl := range m.templates {
		var b strings.Builder
		if e := tmpl.ExecuteTemplate(&b, "subject", nil); e != nil || !strings.Contains(b.String(), "Primer Č") {
			t.Error(file, e)
		}
	}
}
