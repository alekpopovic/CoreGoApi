package jobs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"
)

func signWebhook(req *http.Request, body []byte, secret string, now time.Time) {
	stamp := strconv.FormatInt(now.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	req.Header.Set("X-CoreGo-Timestamp", stamp)
	req.Header.Set("X-CoreGo-Signature", "v1="+hex.EncodeToString(mac.Sum(nil)))
}
