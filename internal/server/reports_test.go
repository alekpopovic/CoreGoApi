package server

import (
	"api.codepop.co.rs/internal/data"
	"net"
	"strings"
	"testing"
	"time"
)

func TestOperationsReports(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = listener.Close() }()
	f.configuration.SMTP.Host = "127.0.0.1"
	f.configuration.SMTP.Port = listener.Addr().(*net.TCPAddr).Port
	f.configuration.Features = map[string]bool{"dashboard": true, "billing": true}
	f.handler = f.routes()
	const email = "reports@example.org"
	const path = "/v1/admin/console/"
	id := f.register(email)
	f.login(email)
	f.request("GET", path+"monthly", "", 403)
	if e = f.models.Permissions.AddForUser(ctx, id, "users:manage"); e != nil {
		t.Fatal(e)
	}
	u, e := f.models.Users.GetByEmail(ctx, email)
	if e != nil {
		t.Fatal(e)
	}
	ref, _, attempt, e := f.models.ReserveCheckout(ctx, u, "report", 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.models.RecordPayment(ctx, ref, attempt, "txn_report", "completed", "NZD", data.PaymentTotals{Total: "2099", Tax: "100", Fee: "30", Earnings: "1969"}, "", time.Now()); e != nil {
		t.Fatal(e)
	}
	if e = f.models.ReserveRefund(ctx, "txn_report", id, "report", "txnitm_report", 199); e != nil {
		t.Fatal(e)
	}
	if e = f.models.RefundStatus(ctx, "txn_report", "adj_report", "approved", time.Now(), "[report]"); e != nil {
		t.Fatal(e)
	}
	rows := f.request("GET", path+"monthly?q=nzd", "", 200)["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["fee_minor"] != "30" || rows[0].(map[string]any)["earnings_minor"] != "1969" || rows[0].(map[string]any)["net_minor"] != "1900" {
		t.Error("monthly totals")
	}
	for _, s := range []string{"organizations?q=sample", "security", "queue?state=failed", "deliveries?state=retrying", "subscriptions?q=enterprise&state=active", "endpoints", "performance", "monthly"} {
		f.request("GET", path+s, "", 200)
	}
	health := f.request("GET", path+"health", "", 200)["services"].(map[string]any)
	if health["smtp_tcp"] != "reachable" || health["postgres"] != "ready" || health["redis"] != "disabled" {
		t.Error(health)
	}
	f.request("GET", path+"queue?q="+strings.Repeat("a", 121), "", 422)
}
