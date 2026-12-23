package jobs

import "testing"

func TestPushEndpoints(t *testing.T) {
	for url, want := range map[string]bool{"https://fcm.googleapis.com/a": true, "https://web.push.apple.com/x": true, "http://web.push.apple.com/x": false, "https://user@fcm.googleapis.com": false, "https://updates.push.services.mozilla.com.invalid": false, "": false} {
		if ValidEndpoint(url) != want {
			t.Errorf("unexpected endpoint decision for %q", url)
		}
	}
}
