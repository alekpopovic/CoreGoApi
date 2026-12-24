package server

import (
	"sync"
	"testing"
	"time"
)

func TestTrialNoticeWindows(t *testing.T) {
	a := newReviewOrg(t, "trialalerts", 1)
	ctx := t.Context()
	for i, h := range []int{80, 50, 10} {
		a.end = a.now.Add(time.Duration(h) * time.Hour)
		a.applyNow("notice"+time.Duration(h).String(), "trialing", 1, i+1)
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if err := a.models.QueueReminders(ctx); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		var n int
		if err := a.models.DB.QueryRowContext(ctx, "SELECT count(*) FROM notices n JOIN deliveries d ON d.notice_id=n.id WHERE n.user_id=$1 AND event='trial_ending' AND channel='email'", a.u.ID).Scan(&n); err != nil || n != i {
			t.Fatal(n, err)
		}
	}
}
