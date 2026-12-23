package jobs

import "testing"

func TestPushEndpoints(t *testing.T) {
	for url, want := range map[string]bool{"https://fcm.googleapis.com/a": true, "https://web.push.apple.com/x": true, "http://web.push.apple.com/x": false, "https://user@fcm.googleapis.com": false, "https://updates.push.services.mozilla.com.invalid": false, "": false} {
		if ValidEndpoint(url) != want {
			t.Errorf("unexpected endpoint decision for %q", url)
		}
	}
}

func TestAccountWebhookIsolation(t *testing.T) {
	t.Setenv("GO_API_USER_WEBHOOKS", `{"1":{"url":"https://example.org/hook","secret":"01234567890123456789012345678901"},"2":{"url":"http://example.org/hook","secret":"01234567890123456789012345678901"}}`)
	for id, want := range map[int64]bool{1: true, 2: false, 3: false} {
		if _, ok := WebhookFor(id); ok != want {
			t.Fatal(id)
		}
	}
}
