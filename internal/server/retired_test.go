package server

import (
	"fmt"
	"testing"
	"time"
)

func TestPaddleRetiredPriceCancellation(t *testing.T) {
	a := newReviewOrg(t, "oldprice", 2)
	ctx := t.Context()
	body := fmt.Sprintf(`{"event_type":"subscription.canceled","event_id":"evt_cancel_review","occurred_at":%q,"data":{"id":%q,"status":"canceled","custom_data":{"corego_ref":%q,"attempt":%q},"items":[{"quantity":2,"price":{"id":"pri_retired"}}]}}`, a.now.Add(time.Minute).Format(time.RFC3339), a.sub, a.ref, a.attempt)
	id, err := a.models.SaveEvent(ctx, "evt_cancel_review", "subscription.canceled", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.svc.Replay(ctx, id); err != nil {
		t.Fatal(err)
	}
	s, err := a.models.ScopedSubscription(ctx, a.u.ID, a.org)
	if err != nil {
		t.Fatal(err)
	}
	blocked := a.models.CanRelease(ctx, a.org)
	if s.Status != "canceled" || s.Tier != "business" || s.Seats != 2 || blocked != nil || s.Pro {
		t.Fatal("cancellation did not release team", s.Status, blocked)
	}
}
