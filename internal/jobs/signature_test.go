package jobs

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebhookSignature(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	signWebhook(req, []byte("payload"), "fixture", time.Unix(123, 0))
	if req.Header.Get("X-CoreGo-Timestamp") != "123" || req.Header.Get("X-CoreGo-Signature") != "v1=dae9cf3d718453f061750dfeb5bb31fde1389be49c1969f9714e9e024c860433" {
		t.Fatal("unexpected headers")
	}
}
