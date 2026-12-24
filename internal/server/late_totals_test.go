package server

import (
	"api.codepop.co.rs/internal/data"
	"testing"
)

func TestPaddleLatePaymentDetails(t *testing.T) {
	a := newReviewOrg(t, "latetotals", 1)
	ctx := t.Context()
	for _, totals := range []data.PaymentTotals{{Total: "2000", Fee: "100"}, {Total: "2000", Fee: "200", Tax: "300"}, {Total: "2000", Tax: "500", Earnings: "1600"}} {
		if err := a.models.RecordPayment(ctx, a.ref, a.attempt, "txn_late", "completed", "USD", totals, "", a.now); err != nil {
			t.Fatal(err)
		}
	}
	var missing bool
	if err := a.models.DB.QueryRowContext(ctx, "SELECT tax_minor IS DISTINCT FROM 300 OR earnings_minor IS DISTINCT FROM 1600 OR fee_minor IS DISTINCT FROM 100 FROM payments WHERE id='txn_late'").Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing {
		t.Fatal("late details missing or existing totals changed")
	}
}
