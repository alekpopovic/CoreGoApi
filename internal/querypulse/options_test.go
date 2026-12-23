package querypulse

import (
	"context"
	"database/sql/driver"
	"testing"
	"time"
)

func TestMinimumDuration(t *testing.T) {
	var calls int
	o := Options{MinimumDuration: time.Second, OnSuccess: func(_ context.Context, _ string, args []any, _ time.Duration) {
		calls++
		if len(args) != 1 || args[0] != "test" {
			t.Fatal("arguments were lost")
		}
	}}
	for _, d := range []time.Duration{time.Millisecond, time.Second} {
		o.onComplete(t.Context(), "", []driver.Value{"test"}, d, nil)
		o.onCompleteNamed(t.Context(), "", []driver.NamedValue{{Value: "test"}}, d, nil)
	}
	if calls != 2 {
		t.Fatalf("got %d logs", calls)
	}
}
