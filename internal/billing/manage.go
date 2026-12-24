package billing

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

var ErrRefundRejected = errors.New("refund rejected by sandbox")
var ErrSeats = errors.New("seat count must cover current members and fit the plan limit")
var ErrPlan = errors.New("unsupported plan or coupon")

func (s Service) Select(plan, coupon string) (Service, error) {
	switch plan {
	case "", "monthly":
	case "business", "enterprise":
		if s.Organization == 0 {
			return s, ErrPlan
		}
		s.Config.Price = s.Config.Business
		if s.SkipTrial {
			s.Config.Price = s.Config.BusinessRenewal
		}
		if plan == "enterprise" {
			s.Config.Price = s.Config.Enterprise
			if s.SkipTrial {
				s.Config.Price = s.Config.EnterpriseRenewal
			}
		}
		if s.Config.Price == "" {
			return s, ErrPlan
		}
		s.ByMember = true
	case "annual":
		if s.Config.Annual == "" {
			return s, ErrPlan
		}
		s.Config.Price = s.Config.Annual
	default:
		return s, ErrPlan
	}
	if coupon != "" {
		if s.Config.Discount == "" || !strings.EqualFold(coupon, s.Config.Coupon) {
			return s, ErrPlan
		}
		s.Discount = s.Config.Discount
	}
	return s, nil
}
func (s Service) Manage(ctx context.Context, u *data.User, action, id string) (any, error) {
	if action == "payments" {
		return s.Models.Payments(ctx, u.ID, s.Organization, "", id)
	}
	var response struct {
		Data struct {
			URL  string
			URLs struct{ General struct{ Overview string } }
		}
	}
	if action == "invoice" {
		if !strings.HasPrefix(id, "txn_") {
			return nil, data.ErrRecordNotFound
		}
		if _, err := s.Models.Payments(ctx, u.ID, s.Organization, id, ""); err != nil {
			return nil, err
		}
		if e := s.call(ctx, "GET", "/transactions/"+url.PathEscape(id)+"/invoice", nil, &response); e != nil {
			return nil, e
		}
		return response.Data.URL, nil
	}
	sub, customer, status, err := s.Models.BillingIdentity(ctx, u.ID, s.Organization)
	if err != nil {
		return nil, err
	}
	path := "/subscriptions/" + url.PathEscape(sub)
	switch action {
	case "portal":
		if customer == "" {
			return nil, data.ErrRecordNotFound
		}
		var customerInfo struct{ Data struct{ Email string } }
		base := "/customers/" + url.PathEscape(customer)
		if e := s.call(ctx, "GET", base, nil, &customerInfo); e != nil {
			return nil, e
		}
		if !strings.EqualFold(customerInfo.Data.Email, u.Email) {
			return nil, data.ErrRecordNotFound
		}
		err = s.call(ctx, "POST", base+"/portal-sessions", map[string]any{"subscription_ids": []string{sub}}, &response)
		return response.Data.URLs.General.Overview, err
	case "resume":
		if status != "paused" {
			return nil, data.ErrEditConflict
		}
		err = s.call(ctx, "POST", path+"/resume", map[string]string{"effective_from": "immediately"}, nil)
	case "uncancel":
		var current struct {
			Data struct {
				Change *struct{ Action string } `json:"scheduled_change"`
			}
		}
		if err = s.call(ctx, "GET", path, nil, &current); err != nil {
			return nil, err
		}
		if current.Data.Change == nil || current.Data.Change.Action != "cancel" {
			return nil, data.ErrEditConflict
		}
		err = s.call(ctx, "PATCH", path, map[string]any{"scheduled_change": nil}, nil)
	case "cancel":
		when := "next_billing_period"
		if status == "paused" {
			when = "immediately"
		}
		err = s.call(ctx, "POST", path+"/cancel", map[string]string{"effective_from": when}, nil)
	case "change", "preview":
		if status == "paused" {
			return nil, data.ErrEditConflict
		}
		if e := s.countSeats(ctx, u); e != nil {
			return nil, e
		}
		input := map[string]any{"items": []any{map[string]any{"price_id": s.Config.Price, "quantity": max(s.Seats, 1)}}, "proration_billing_mode": "prorated_next_billing_period"}
		if action == "preview" {
			var result struct {
				Data struct {
					Currency string `json:"currency_code"`
					Next     *struct {
						Details struct {
							Totals map[string]any `json:"totals"`
						} `json:"details"`
					} `json:"next_transaction"`
					Recurring *struct {
						Totals map[string]any `json:"totals"`
					} `json:"recurring_transaction_details"`
				}
			}
			if e := s.call(ctx, "PATCH", path+"/preview", input, &result); e != nil {
				return nil, e
			}
			if result.Data.Currency == "" {
				return nil, ErrProvider
			}
			return result.Data, nil
		}
		plan := "monthly"
		if s.Config.Price != "" && s.Config.Price == s.Config.Annual {
			plan = "annual"
		}
		if s.ByMember {
			plan = "business"
			if s.Config.Price == s.Config.EnterpriseRenewal || s.Config.Price == s.Config.Enterprise {
				plan = "enterprise"
			}
		}
		c := data.PlanChange{Sub: sub, Plan: plan, Price: s.Config.Price, Seats: max(s.Seats, 1)}
		if e := s.Models.SubmitChange(ctx, u.ID, s.Organization, c); e != nil {
			return nil, e
		}
		err = s.sendChange(ctx, c)
	default:
		return nil, ErrPlan
	}
	if errors.Is(err, errRejected) {
		return nil, ErrProvider
	}
	return "submitted", err
}

func (s *Service) countSeats(ctx context.Context, u *data.User) error {
	if !s.ByMember {
		return nil
	}
	tier := "business"
	if s.Config.Price == s.Config.Enterprise || s.Config.Price == s.Config.EnterpriseRenewal {
		tier = "enterprise"
	}
	n, limit, e := s.Models.BillableMembers(ctx, u.ID, s.Organization, tier)
	if e != nil {
		return e
	}
	if s.Seats == 0 {
		s.Seats = n
	}
	if s.Seats < n || s.Seats > min(limit, 1000) {
		return ErrSeats
	}
	return nil
}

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
