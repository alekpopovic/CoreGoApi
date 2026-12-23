package billing

import (
	"api.codepop.co.rs/internal/config"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestSandboxOnly(t *testing.T) {
	s := Service{Config: config.Paddle{Price: "pri_fixture"}, Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://sandbox-api.paddle.com/transactions" || r.Method != "POST" {
			t.Fatal("invalid destination")
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "pri_fixture") || !strings.Contains(string(body), "corego_ref") {
			t.Fatal("missing price or reference")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"checkout":{"url":"https://example.org/pay"}}}`))}, nil
	})}
	link, err := s.create(t.Context(), "fixture", "test")
	if err != nil || link != "https://example.org/pay" {
		t.Fatal("checkout failed")
	}
}

func TestCatalog(t *testing.T) {
	s := Service{Config: config.Paddle{Price: "monthly", Annual: "year", Coupon: "TEST", Discount: "discount"}}
	annual, e := s.Select("annual", "test")
	if e != nil || annual.Config.Price != "year" || annual.Discount != "discount" {
		t.Fatal("catalog selection")
	}
	if _, e = s.Select("annual", "unlisted"); e != ErrPlan {
		t.Fatal("unlisted discount")
	}
	s.Transport = transport(func(*http.Request) (*http.Response, error) { return nil, io.ErrClosedPipe })
	if e = s.call(t.Context(), "GET", "/transactions", nil, nil); e != ErrProvider {
		t.Fatal("provider outage")
	}
}
