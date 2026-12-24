package billing

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"errors"
	"net/url"
	"strings"
)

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
	case "pause":
		if status != "active" {
			return nil, data.ErrEditConflict
		}
		err = s.call(ctx, "POST", path+"/pause", map[string]string{"effective_from": "next_billing_period"}, nil)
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
			plan = s.teamTier()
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
