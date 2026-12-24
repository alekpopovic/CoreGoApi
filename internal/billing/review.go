package billing

import (
	"context"
	"net/url"
	"strings"
)

// Recheck only reads provider records. It never resends a financial request.
func (s Service) Recheck(ctx context.Context, key string) error {
	kind, id, _ := strings.Cut(key, ":")
	if len(id) > 92 || len(id) < 5 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
		return ErrPlan
	}
	var resource, eventKind string
	switch {
	case kind == "refund" && strings.HasPrefix(id, "txn_"):
		adj, ref, e := s.Models.PendingRefund(ctx, id)
		if e != nil {
			return e
		}
		return s.findRefund(ctx, id, adj, ref)
	case kind == "payment" && strings.HasPrefix(id, "txn_"):
		resource, eventKind = "transactions", "transaction.updated"
	case kind == "plan" && strings.HasPrefix(id, "sub_"):
		resource, eventKind = "subscriptions", "subscription.updated"
	default:
		return ErrPlan
	}
	var result struct{ Data providerRecord }
	if e := s.call(ctx, "GET", "/"+resource+"/"+url.PathEscape(id), nil, &result); e != nil {
		return e
	}
	d := result.Data
	if d.ID != id || d.Custom.Reference == "" || d.Updated.IsZero() || d.Status == "" {
		return ErrProvider
	}
	return s.apply(ctx, event{ID: "review-" + d.ID + "-" + d.Updated.UTC().String(), Kind: eventKind, Data: d, At: d.Updated})
}
