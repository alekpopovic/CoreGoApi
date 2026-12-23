package config

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv("GO_API_DB_DSN", "postgres://localhost/test")
	t.Setenv("GO_API_PORT", "4900")
	t.Setenv("GO_API_HOME", ".")
	t.Setenv("GO_API_MFA_KEY", "")
	t.Setenv("SMTP_PORT", "1025")
	t.Setenv("TRUSTED_PROXY_IP", "127.0.0.1")
	t.Setenv("CORS_ORIGINS", "https://example.org, https://other.example.org")
	c, err := Load([]string{"-port=4990"})
	if err != nil || c.Port != 4990 || c.SMTP.Port != 1025 || c.Origins[1] != "https://other.example.org" {
		t.Fatalf("load failed: %v", err)
	}
	for name, value := range map[string]string{"GO_API_WORKERS": "33", "GO_API_PORT": "0", "GO_API_DB_DSN": "", "TRUSTED_PROXY_IP": "not-an-ip", "SMTP_PORT": "abc", "GO_API_LIMITER_BURST": "0", "GO_API_MFA_KEY": "short", "GO_API_DB_MAX_IDLE_TIME": "invalid"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := Load(nil); err == nil {
				t.Fatal("invalid setting accepted")
			}
		})
	}
}

func TestFeatures(t *testing.T) {
	t.Setenv("GO_API_DB_DSN", "unused")
	t.Setenv("GO_API_FEATURES", "api-keys, dashboard")
	c, err := Load(nil)
	if err != nil || !c.Features["api-keys"] || !c.Features["dashboard"] || c.Features["billing"] {
		t.Fatal("incorrect flags")
	}
	t.Setenv("GO_API_FEATURES", "unknown")
	if _, err := Load(nil); err == nil {
		t.Fatal("unknown feature accepted")
	}
}

func TestCatalogSettings(t *testing.T) {
	t.Setenv("GO_API_DB_DSN", "unused")
	t.Setenv("GO_API_FEATURES", "billing")
	t.Setenv("PADDLE_SANDBOX_API_KEY", "fixture")
	t.Setenv("PADDLE_SANDBOX_WEBHOOK_SECRET", "fixture")
	t.Setenv("PADDLE_SANDBOX_PRICE_ID", "pri_primary")
	t.Setenv("PADDLE_SANDBOX_BUSINESS_PRICE_ID", "pri_business")
	t.Setenv("PADDLE_SANDBOX_ENTERPRISE_PRICE_ID", "pri_business")
	if _, e := Load(nil); e == nil {
		t.Fatal("duplicate price")
	}
	t.Setenv("PADDLE_SANDBOX_ENTERPRISE_PRICE_ID", "pri_enterprise")
	t.Setenv("GO_API_PREVIOUS_MFA_KEY", "invalid")
	if _, e := Load(nil); e == nil {
		t.Fatal("invalid rotation accepted")
	}
	t.Setenv("GO_API_PREVIOUS_MFA_KEY", "")
	c, e := Load(nil)
	if e != nil || c.Paddle.Enterprise != "pri_enterprise" {
		t.Fatal(e)
	}
}

func TestLocalBillingWithoutWebhook(t *testing.T) {
	t.Setenv("GO_API_DB_DSN", "unused")
	t.Setenv("GO_API_FEATURES", "billing")
	t.Setenv("PADDLE_SANDBOX_API_KEY", "fixture")
	t.Setenv("PADDLE_SANDBOX_WEBHOOK_SECRET", "")
	t.Setenv("PADDLE_SANDBOX_PRICE_ID", "pri_primary")
	if _, err := Load([]string{"-env=development"}); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"production", "staging", ""} {
		if _, err := Load([]string{"-env=" + env}); err == nil {
			t.Fatalf("missing webhook secret accepted for %q", env)
		}
	}
}

func TestDeploymentBrand(t *testing.T) {
	t.Setenv("GO_API_DB_DSN", "unused")
	t.Setenv("GO_API_BRAND", "Primer Č")
	if c, err := Load(nil); err != nil || c.Brand != "Primer Č" {
		t.Fatal("valid brand", err)
	}
	for _, name := range []string{"Hi\r\nBcc", "<script>", " "} {
		t.Setenv("GO_API_BRAND", name)
		if _, err := Load(nil); err == nil {
			t.Fatal("unsafe brand")
		}
	}
}
