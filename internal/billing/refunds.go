package billing

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
)

var ErrRefundRejected = errors.New("refund rejected by sandbox")

// Refund records the intent before calling Paddle. Ambiguous outcomes require reconciliation.
func (s Service) Refund(ctx context.Context, id, reason string, actor int64) error {
	return s.RefundItem(ctx, id, reason, actor, "", 0)
}

func (s Service) RefundItem(ctx context.Context, id, reason string, actor int64, item string, amount int64) error {
	return s.Adjust(ctx, id, reason, actor, item, amount, "")
}

func (s Service) Adjust(ctx context.Context, id, reason string, actor int64, item string, amount int64, key string) error {
	if len(key) > 128 || (item == "" && amount != 0) || (item != "" && (!strings.HasPrefix(item, "txnitm_") || amount <= 0)) {
		return ErrPlan
	}
	ref := rand.Text()
	if err := s.Models.ReserveAdjustment(ctx, id, actor, ref, item, amount, key); err != nil {
		return err
	}
	var out struct{ Data providerRecord }
	reason += " [" + ref + "]"
	payload := map[string]any{"action": "refund", "type": "full", "transaction_id": id, "reason": reason}
	if item != "" {
		payload["type"] = "partial"
		payload["items"] = []map[string]string{{"item_id": item, "type": "partial", "amount": strconv.FormatInt(amount, 10)}}
	}
	if err := s.call(ctx, "POST", "/adjustments", payload, &out); err != nil {
		if errors.Is(err, errRejected) {
			if e := s.Models.RejectAdjustment(context.WithoutCancel(ctx), ref); e != nil {
				return e
			}
			return ErrRefundRejected
		}
		return err
	}
	if out.Data.ID == "" || out.Data.Status == "" {
		return ErrProvider
	}
	return s.Models.RefundStatus(context.WithoutCancel(ctx), id, out.Data.ID, out.Data.Status, out.Data.Updated, reason, out.Data.Totals.Total)
}
