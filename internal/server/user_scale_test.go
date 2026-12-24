package server

import (
	"api.codepop.co.rs/internal/data"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestAccountScale(t *testing.T) {
	if os.Getenv("COREGO_ACCOUNT_SCALE") != "isolated" {
		t.Skip("make load-users")
	}
	f := setup(t)
	ctx := t.Context()
	db := f.models.DB
	var empty bool
	if e := db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT FROM users)").Scan(&empty); e != nil || !empty {
		t.Fatal("requires a fresh database")
	}
	for _, q := range []string{
		`INSERT INTO users(name,email,password_hash,activated) SELECT 'Member '||n,'scale-'||n||'@example.invalid','fixture',true FROM generate_series(1,1000000) n`,
		`INSERT INTO billing_accounts(user_id,reference) SELECT id,'ref'||id FROM users ORDER BY id LIMIT 250000`,
		`INSERT INTO subscriptions(id,user_id,event_id,occurred_at,status,tier,valid_until,currency,annual_minor)
   SELECT 'sub_'||user_id,user_id,'evt_'||user_id,now(),'active','pro',now()+interval '1 month','USD',12000 FROM billing_accounts`,
		"ANALYZE users", "ANALYZE subscriptions", "ANALYZE billing_accounts",
	} {
		if _, e := db.ExecContext(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	var summary struct{ Accounts, Active int }
	b, e := f.models.Dashboard(ctx)
	if e != nil || json.Unmarshal(b, &summary) != nil || summary.Accounts != 1000000 || summary.Active != 250000 {
		t.Fatal("dashboard totals", e)
	}
	for _, mode := range []string{"users", "subscriptions"} {
		durations := make([]time.Duration, 200)
		var wg sync.WaitGroup
		for worker := range 8 {
			wg.Go(func() {
				for i := worker; i < len(durations); i += 8 {
					start := time.Now()
					rows, err := f.models.AdminRows(ctx, mode, "", "active", int64(i*1200), "", data.AdminFilter{})
					durations[i] = time.Since(start)
					var list []json.RawMessage
					if err != nil || json.Unmarshal(rows, &list) != nil || len(list) != 50 {
						t.Error(mode, "page", err)
						return
					}
				}
			})
		}
		wg.Wait()
		slices.Sort(durations)
		t.Logf("%s 200 reads p95=%v p99=%v", mode, durations[189], durations[197])
	}
}
