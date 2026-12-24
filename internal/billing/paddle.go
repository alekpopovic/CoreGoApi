package billing

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	paddle "github.com/PaddleHQ/paddle-go-sdk/v4"
	"go.opentelemetry.io/otel"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

var errRejected = errors.New("checkout rejected")
var ErrProvider = errors.New("sandbox checkout unavailable")
var ErrSignature = errors.New("invalid notification signature")
var ErrPayload = errors.New("invalid subscription event")

type Service struct {
	Breaker             *ReadBreaker
	Seats               int
	ByMember, SkipTrial bool
	Models              data.Models
	Config              config.Paddle
	Transport           http.RoundTripper
	Discount            string
	Organization        int64
}

func (s Service) Checkout(ctx context.Context, user *data.User) (string, error) {
	if err := s.countSeats(ctx, user); err != nil {
		return "", err
	}
	suffix := ""
	if s.ByMember {
		suffix = ":" + strconv.Itoa(s.Seats)
	}
	ref, link, attempt, err := s.Models.ReserveSeats(ctx, user, s.Config.Price+":"+s.Discount+":"+strconv.FormatInt(s.Organization, 10)+suffix, s.Organization, s.Seats, s.ByMember && !s.SkipTrial)
	if err != nil || link != "" {
		return link, err
	}
	link, err = s.create(ctx, ref, attempt)
	if errors.Is(err, errRejected) {
		if e := s.Models.ReleaseRejected(ctx, ref, attempt); e != nil {
			return "", e
		}
		return "", ErrProvider
	}
	if err != nil {
		return "", err
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return link, s.Models.SaveCheckout(save, ref, attempt, link)
}
func (s Service) create(ctx context.Context, ref, attempt string) (string, error) {
	ctx, span := otel.Tracer("coregoapi/billing").Start(ctx, "billing.create")
	defer span.End()
	input := map[string]any{"items": []any{map[string]any{"price_id": s.Config.Price, "quantity": max(1, s.Seats)}}, "custom_data": map[string]string{"corego_ref": ref, "attempt": attempt}}
	if s.Discount != "" {
		input["discount_id"] = s.Discount
	}
	body, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://sandbox-api.paddle.com/transactions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.Config.Key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: s.Transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", ErrProvider
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case 400, 401, 403, 404, 422, 429:
		return "", errRejected
	}
	var out struct {
		Data struct{ Checkout struct{ URL string } }
	}
	if res.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return "", ErrProvider
	}
	link, err := url.Parse(out.Data.Checkout.URL)
	if err != nil || link.Scheme != "https" || link.Host == "" || link.User != nil {
		return "", ErrProvider
	}
	return link.String(), nil
}

type event struct {
	ID   string         `json:"event_id"`
	Kind string         `json:"event_type"`
	At   time.Time      `json:"occurred_at"`
	Data providerRecord `json:"data"`
}
type providerRecord struct {
	Action, Reason string
	Transaction    string `json:"transaction_id"`
	ID, Status     string
	Customer       string    `json:"customer_id"`
	Currency       string    `json:"currency_code"`
	Updated        time.Time `json:"updated_at"`
	Checkout       struct{ URL string }
	Details        struct{ Totals data.PaymentTotals }
	Totals         struct{ Total string }
	Custom         struct {
		Attempt   string `json:"attempt"`
		Reference string `json:"corego_ref"`
	} `json:"custom_data"`
	Period struct {
		Until *time.Time `json:"ends_at"`
	} `json:"current_billing_period"`
	Items []struct {
		Quantity int
		Price    struct {
			ID   string
			Unit struct {
				Amount   string
				Currency string `json:"currency_code"`
			} `json:"unit_price"`
		}
	}
}

func (s Service) Receive(r *http.Request) error {
	if s.Config.Secret == "" {
		return ErrSignature
	}
	ok, err := paddle.NewWebhookVerifier(s.Config.Secret, paddle.VerifierWithTimestampTolerance(5*time.Second)).Verify(r)
	if err != nil || !ok {
		return ErrSignature
	}
	var e event
	dec := json.NewDecoder(r.Body)
	if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF {
		return ErrPayload
	}
	if e.ID == "" || e.Kind == "" {
		return ErrPayload
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	id, err := s.Models.SaveEvent(r.Context(), e.ID, e.Kind, payload)
	if err != nil {
		return err
	}
	return s.Replay(r.Context(), id)
}

// Replay uses the original verified record. Application is idempotent by provider timestamp.
func (s Service) Replay(ctx context.Context, id int64) error {
	payload, err := s.Models.PendingEvent(ctx, id)
	if err != nil || payload == nil {
		return err
	}
	var e event
	if json.Unmarshal(payload, &e) != nil {
		return ErrPayload
	}
	if err = s.apply(ctx, e); err != nil {
		return err
	}
	return s.Models.CompleteEvent(ctx, id)
}
func (s Service) apply(ctx context.Context, e event) error {
	switch e.Kind {
	case "adjustment.created", "adjustment.updated":
		if e.Data.Action != "refund" || e.Data.Transaction == "" || e.Data.ID == "" || e.At.IsZero() {
			return nil
		}
		return s.Models.RefundStatus(ctx, e.Data.Transaction, e.Data.ID, e.Data.Status, e.At, e.Data.Reason, e.Data.Totals.Total)
	case "transaction.created", "transaction.updated", "transaction.completed", "transaction.canceled", "transaction.paid", "transaction.payment_failed":
		d := e.Data
		if d.Custom.Reference == "" || d.ID == "" || e.At.IsZero() {
			return nil
		}
		return s.Models.RecordPayment(ctx, d.Custom.Reference, d.Custom.Attempt, d.ID, d.Status, d.Currency, d.Details.Totals, d.Checkout.URL, e.At)
	case "subscription.created", "subscription.updated", "subscription.activated", "subscription.canceled", "subscription.paused", "subscription.resumed", "subscription.past_due", "subscription.trialing":
	default:
		return nil
	}
	d := e.Data
	if d.Custom.Reference == "" {
		return nil
	}
	if e.ID == "" || d.ID == "" || e.At.IsZero() || d.Status == "" {
		return ErrPayload
	}
	plan := data.Pricing{Tier: "pro", Seats: 1, Periods: 12, GraceDays: s.Config.GraceDays}
	matched := false
	for _, item := range d.Items {
		if item.Price.ID == "" {
			continue
		}
		switch item.Price.ID {
		case s.Config.BusinessAnnual, s.Config.BusinessAnnualRenewal:
			plan.Tier = "business"
			plan.Periods = 1
		case s.Config.EnterpriseAnnual, s.Config.EnterpriseAnnualRenewal:
			plan.Tier = "enterprise"
			plan.Periods = 1
		case s.Config.Price:
		case s.Config.Annual:
			plan.Periods = 1
		case s.Config.Business, s.Config.BusinessRenewal:
			plan.Tier = "business"
		case s.Config.Enterprise, s.Config.EnterpriseRenewal:
			plan.Tier = "enterprise"
		default:
			continue
		}
		matched = true
		plan.Price = item.Price.ID
		plan.Seats = max(item.Quantity, 1)
		plan.Currency = item.Price.Unit.Currency
		plan.Amount = item.Price.Unit.Amount
		break
	}
	if !matched && d.Status != "canceled" {
		d.Status = "unrecognized_plan"
	}
	return s.Models.ApplySubscription(ctx, d.Custom.Reference, d.ID, e.ID, d.Status, d.Customer, d.Custom.Attempt, d.Period.Until, e.At, plan)
}
