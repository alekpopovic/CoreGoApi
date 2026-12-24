package billing

import (
	"api.codepop.co.rs/internal/config"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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

func TestRejectedProviderResponses(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{503, "{}"}, {302, "{}"}, {200, "invalid"}, {200, `{"data":{"checkout":{"url":"http://example.org"}}}`},
	} {
		s := Service{Transport: transport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		if _, e := s.create(t.Context(), "fixture", "attempt"); e != ErrProvider {
			t.Fatal("accepted invalid checkout response")
		}
		if tc.status != 200 || tc.body == "invalid" {
			var out any
			if e := s.call(t.Context(), "GET", "/subscriptions", nil, &out); e != ErrProvider {
				t.Fatal("accepted invalid subscription response")
			}
		}
	}
	s := Service{}
	if _, e := s.Select("annual", ""); e != ErrPlan {
		t.Fatal("missing annual price")
	}
	if e := s.apply(t.Context(), event{Kind: "unrelated"}); e != nil {
		t.Fatal(e)
	}
	if e := s.apply(t.Context(), event{Kind: "transaction.updated"}); e != nil {
		t.Fatal(e)
	}
	if e := s.apply(t.Context(), event{Kind: "subscription.updated"}); e != nil {
		t.Fatal(e)
	}
}

func TestReadBreaker(t *testing.T) {
	b := &ReadBreaker{}
	for range 5 {
		b.record(true)
	}
	if b.allow(time.Now()) {
		t.Fatal("open breaker admitted call")
	}
	future := time.Now().Add(time.Minute)
	if !b.allow(future) || b.allow(future) {
		t.Fatal("expected one probe")
	}
	b.record(false)
	calls := 0
	s := Service{Breaker: b, Transport: transport(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 2 {
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		return nil, io.ErrClosedPipe
	})}
	if e := s.call(t.Context(), "GET", "/subscriptions", nil, nil); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
	if e := s.call(t.Context(), "POST", "/transactions", nil, nil); e != ErrProvider || calls != 3 {
		t.Fatal("mutation retried")
	}
}

func TestTeamCatalog(t *testing.T) {
	s := Service{Config: config.Paddle{Price: "pri_pro", Business: "pri_team"}}
	if _, e := s.Select("business", ""); e != ErrPlan {
		t.Fatal("personal seat plan")
	}
	s.Organization = 1
	if _, e := s.Select("enterprise", ""); e != ErrPlan {
		t.Fatal("missing price")
	}
	if team, e := s.Select("business", ""); e != nil || !team.ByMember || team.Config.Price != "pri_team" {
		t.Fatal("seat price selection")
	}
}

func TestCatalogNames(t *testing.T) {
	s := Service{Config: config.Paddle{
		Price: "monthly-id", Annual: "yearly-id",
		Business: "b", BusinessRenewal: "br", Enterprise: "e", EnterpriseRenewal: "er",
		BusinessAnnual: "ba", BusinessAnnualRenewal: "bar", EnterpriseAnnual: "ea", EnterpriseAnnualRenewal: "ear",
	}}
	for price, want := range map[string]string{
		"": "", "retired": "", "monthly-id": "monthly", "yearly-id": "annual",
		"b": "business", "br": "business", "e": "enterprise", "er": "enterprise",
		"ba": "business_annual", "bar": "business_annual", "ea": "enterprise_annual", "ear": "enterprise_annual",
	} {
		if got := s.PlanName(price); got != want {
			t.Errorf("mapped %q to %q, want %q", price, got, want)
		}
	}
}
