package billing

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"net/url"
	"time"
)

func (s Service) Schedule(ctx context.Context, u *data.User, plan string, due time.Time) error {
	if (s.Organization > 0) != s.ByMember || s.Config.Price == "" || !due.After(time.Now()) || due.After(time.Now().AddDate(1, 0, 0)) {
		return ErrPlan
	}
	if e := s.countSeats(ctx, u); e != nil {
		return e
	}
	sub, _, _, e := s.Models.BillingIdentity(ctx, u.ID, s.Organization)
	if e != nil {
		return e
	}
	if s.ByMember {
		plan = s.PlanName(s.Config.Price)
	}
	return s.Models.Schedule(ctx, u.ID, s.Organization, data.PlanChange{Sub: sub, Plan: plan, Price: s.Config.Price, Seats: max(s.Seats, 1)}, due)
}
func (s Service) Dispatch(ctx context.Context) error {
	p := s.Config
	c, e := s.Models.DueChange(ctx, p.BusinessAnnual, p.BusinessAnnualRenewal, p.EnterpriseAnnual, p.EnterpriseAnnualRenewal)
	if e != nil || c.Price == "" {
		return e
	}
	return s.sendChange(ctx, c)
}
func (s Service) sendChange(ctx context.Context, c data.PlanChange) error {
	input := map[string]any{"items": []any{map[string]any{"price_id": c.Price, "quantity": c.Seats}}, "proration_billing_mode": "prorated_next_billing_period"}
	e := s.call(ctx, "PATCH", "/subscriptions/"+url.PathEscape(c.Sub), input, nil)
	if e == errRejected {
		if err := s.Models.RejectChange(context.WithoutCancel(ctx), c); err != nil {
			return err
		}
		return ErrProvider
	}
	return e
}
