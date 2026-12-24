package data

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

var couponCode = regexp.MustCompile("^[A-Z0-9_-]{3,32}$")
var discountID = regexp.MustCompile("^dsc_[a-zA-Z0-9]{1,60}$")
var ErrCoupon = errors.New("invalid coupon or discount")

func (m Models) SaveCoupon(ctx context.Context, code, discount string, enabled bool) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !couponCode.MatchString(code) || !discountID.MatchString(discount) {
		return ErrCoupon
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := m.Users.DB.ExecContext(ctx, `INSERT INTO checkout_coupons(code,discount,enabled) VALUES($1,$2,$3)
 ON CONFLICT(code) DO UPDATE SET discount=excluded.discount,enabled=excluded.enabled,updated_at=now()`, code, discount, enabled)
	return err
}

// Coupon overrides the environment mapping, including when an operator has disabled it.
func (m Models) Coupon(ctx context.Context, code string) (discount string, found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err = m.DB.QueryRowContext(ctx, "SELECT CASE WHEN enabled THEN discount ELSE '' END FROM checkout_coupons WHERE code=$1", strings.ToUpper(code)).Scan(&discount)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return discount, err == nil, err
}
