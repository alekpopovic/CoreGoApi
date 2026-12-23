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
