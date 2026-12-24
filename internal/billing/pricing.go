package billing

import (
	"api.codepop.co.rs/internal/data"
	"context"
	"errors"
	"strings"
)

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
