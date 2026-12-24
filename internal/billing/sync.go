package billing

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"go.opentelemetry.io/otel"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errTransient = errors.New("temporary provider failure")

func (s Service) once(ctx context.Context, method, path string, input, out any) error {
	ctx, span := otel.Tracer("coregoapi").Start(ctx, "paddle."+method)
	defer span.End()
	var body bytes.Buffer
	if input != nil {
		if err := json.NewEncoder(&body).Encode(input); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://sandbox-api.paddle.com"+path, &body)
	if err != nil {
		return ErrProvider
	}
	req.Header.Set("Authorization", "Bearer "+s.Config.Key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: s.Transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if method == "GET" && err != nil {
		return errTransient
	}
	if err != nil {
		return ErrProvider
	}
	defer func() { _ = res.Body.Close() }()
	if method == "GET" && res.StatusCode >= 500 {
		return errTransient
	}
	if (path == "/adjustments" && method == "POST") || (method == "PATCH" && strings.HasPrefix(path, "/subscriptions/") && !strings.HasSuffix(path, "/preview")) {
		switch res.StatusCode {
		case 400, 401, 403, 404, 422:
			return errRejected
		}
	}
	if res.StatusCode/100 != 2 {
		return ErrProvider
	}
	if out != nil && json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out) != nil {
		return ErrProvider
	}
	return nil
}
func (s Service) syncPage(ctx context.Context, collection string) error {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	cursor, since, err := s.Models.ClaimSync(ctx, collection)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	path := "/" + collection + "?per_page=100&order_by=id%5BDESC%5D"
	// Subscriptions require full pagination. Transactions support an updated-at filter.
	if collection == "transactions" && since != nil {
		path += "&updated_at%5BGTE%5D=" + url.QueryEscape(since.UTC().Format(time.RFC3339))
	}
	if cursor != "" {
		path += "&after=" + url.QueryEscape(cursor)
	}
	var page struct {
		Data []providerRecord
		Meta struct {
			Pagination struct {
				More bool `json:"has_more"`
			}
		}
	}
	if err = s.call(ctx, "GET", path, nil, &page); err != nil {
		return err
	}
	kind := "subscription.updated"
	if collection == "transactions" {
		kind = "transaction.updated"
	}
	next := ""
	for _, d := range page.Data {
		if d.Custom.Reference != "" {
			if err = s.apply(ctx, event{Kind: kind, Data: d, At: d.Updated, ID: "sync-" + d.ID + "-" + d.Updated.UTC().Format(time.RFC3339Nano)}); err != nil {
				return err
			}
		}
		if page.Meta.Pagination.More {
			next = d.ID
		}
	}
	if page.Meta.Pagination.More && (next == "" || next == cursor) {
		return ErrProvider
	}
	return s.Models.FinishSync(ctx, collection, next)
}
func (s Service) Run(ctx context.Context, logger *slog.Logger) {
	ticks := time.NewTicker(5 * time.Second)
	defer ticks.Stop()
	for {
		s.RetryEvents(ctx, logger)
		if err := s.Dispatch(ctx); err != nil && ctx.Err() == nil {
			logger.Error("Paddle plan change requires review")
		}
		s.Reconcile(ctx, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		}
	}
}

// Reconcile processes at most one leased page per collection and one pending refund.
func (s Service) Reconcile(ctx context.Context, logger *slog.Logger) {
	for _, collection := range []string{"transactions", "subscriptions"} {
		if err := s.syncPage(ctx, collection); err != nil && ctx.Err() == nil {
			logger.Error("Paddle reconciliation failed", "collection", collection)
		}
	}
	if err := s.syncRefund(ctx); err != nil && ctx.Err() == nil {
		logger.Error("Paddle refund reconciliation failed")
	}
}

// Recover ambiguous POSTs by their unique reference without issuing another refund.
func (s Service) syncRefund(ctx context.Context) error {
	payment, adjustment, ref, err := s.Models.ClaimRefundCheck(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.findRefund(ctx, payment, adjustment, ref)
}
func (s Service) findRefund(ctx context.Context, payment, adjustment, ref string) error {
	var err error
	path := "/adjustments?id=" + url.QueryEscape(adjustment)
	if adjustment == "" {
		path = "/adjustments?per_page=50&action=refund&transaction_id=" + url.QueryEscape(payment)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cursor := ""
	for {
		requestPath := path
		if cursor != "" {
			requestPath += "&after=" + url.QueryEscape(cursor)
		}
		var page struct {
			Data []providerRecord
			Meta struct {
				Pagination struct {
					More bool `json:"has_more"`
				}
			}
		}
		if err = s.call(ctx, "GET", requestPath, nil, &page); err != nil {
			return err
		}
		for _, item := range page.Data {
			if item.Transaction != payment || item.Action != "refund" || item.ID == "" || item.Status == "" || item.Updated.IsZero() {
				continue
			}
			if adjustment != "" && item.ID != adjustment || adjustment == "" && !strings.HasSuffix(item.Reason, "["+ref+"]") {
				continue
			}
			return s.Models.RefundStatus(ctx, payment, item.ID, item.Status, item.Updated, item.Reason, item.Totals.Total)
		}
		if adjustment != "" || !page.Meta.Pagination.More || len(page.Data) == 0 {
			break
		}
		next := page.Data[len(page.Data)-1].ID
		if next == "" || next == cursor || ctx.Err() != nil {
			break
		}
		cursor = next
	}
	return ErrProvider
}

func (s Service) RetryEvents(ctx context.Context, logger *slog.Logger) {
	for range 10 {
		id, err := s.Models.ClaimEvent(ctx)
		if errors.Is(err, sql.ErrNoRows) || ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Error("Paddle event claim failed")
			return
		}
		if err = s.Replay(ctx, id); err != nil {
			logger.Error("Paddle event retry failed", "inbox_id", id)
		}
	}
}
