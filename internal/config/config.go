package config

import (
	"encoding/base64"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"
)

type Paddle struct {
	BusinessAnnual, BusinessAnnualRenewal, EnterpriseAnnual, EnterpriseAnnualRenewal                       string
	GraceDays                                                                                              int
	BusinessRenewal, EnterpriseRenewal, Key, Secret, Price, Annual, Business, Enterprise, Coupon, Discount string
}
type Config struct {
	DemoBilling            bool
	Brand                  string
	AuditDays              int
	RPID, RPOrigin         string
	Clamd                  string
	Paddle                 Paddle
	Features               map[string]bool
	Workers                int
	Tracing                bool
	MetricsToken           string
	MFAKey, PreviousMFAKey []byte
	Home                   string
	AutoMigrate            bool
	Port                   int
	Environment            string
	Origins                []string
	TrustedProxy           string
	DB                     struct {
		DSN          string
		MaxOpenConns int
		MaxIdleConns int
		MaxIdleTime  string
	}
	Limiter struct {
		RPS     float64
		Burst   int
		Enabled bool
	}
	SMTP struct {
		Host     string
		Port     int
		Username string
		Password string
		Sender   string
	}
}

func Load(args []string) (Config, error) {
	var c Config
	c.Brand = os.Getenv("GO_API_BRAND")
	if c.Brand == "" {
		c.Brand = "CoreGoApi"
	}
	if !regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N} ._-]{0,59}$`).MatchString(c.Brand) {
		return c, fmt.Errorf("invalid GO_API_BRAND")
	}
	c.RPID = os.Getenv("WEBAUTHN_RP_ID")
	c.RPOrigin = os.Getenv("WEBAUTHN_ORIGIN")
	if c.RPID != "" && c.RPOrigin == "" {
		return c, fmt.Errorf("missing WebAuthn origin")
	}
	c.Clamd = os.Getenv("CLAMD_ADDR")
	c.Features = make(map[string]bool)
	for _, raw := range strings.Split(os.Getenv("GO_API_FEATURES"), ",") {
		name := strings.TrimSpace(raw)
		switch name {
		case "":
			continue
		case "api-keys", "dashboard", "billing", "quotas":
			c.Features[name] = true
		default:
			return c, fmt.Errorf("unknown GO_API_FEATURES entry")
		}
	}
	if c.Features["billing"] {
		c.Paddle = Paddle{Key: os.Getenv("PADDLE_SANDBOX_API_KEY"), Secret: os.Getenv("PADDLE_SANDBOX_WEBHOOK_SECRET"), Price: os.Getenv("PADDLE_SANDBOX_PRICE_ID")}
		c.Paddle.Annual = os.Getenv("PADDLE_SANDBOX_ANNUAL_PRICE_ID")
		c.Paddle.Business = os.Getenv("PADDLE_SANDBOX_BUSINESS_PRICE_ID")
		c.Paddle.Enterprise = os.Getenv("PADDLE_SANDBOX_ENTERPRISE_PRICE_ID")
		c.Paddle.BusinessRenewal = os.Getenv("PADDLE_SANDBOX_BUSINESS_RENEWAL_PRICE_ID")
		c.Paddle.EnterpriseRenewal = os.Getenv("PADDLE_SANDBOX_ENTERPRISE_RENEWAL_PRICE_ID")
		c.Paddle.BusinessAnnual = os.Getenv("PADDLE_SANDBOX_BUSINESS_ANNUAL_PRICE_ID")
		c.Paddle.BusinessAnnualRenewal = os.Getenv("PADDLE_SANDBOX_BUSINESS_ANNUAL_RENEWAL_PRICE_ID")
		c.Paddle.EnterpriseAnnual = os.Getenv("PADDLE_SANDBOX_ENTERPRISE_ANNUAL_PRICE_ID")
		c.Paddle.EnterpriseAnnualRenewal = os.Getenv("PADDLE_SANDBOX_ENTERPRISE_ANNUAL_RENEWAL_PRICE_ID")
		seen := map[string]bool{}
		for _, price := range []string{c.Paddle.Price, c.Paddle.Annual, c.Paddle.Business, c.Paddle.Enterprise, c.Paddle.BusinessRenewal, c.Paddle.EnterpriseRenewal, c.Paddle.BusinessAnnual, c.Paddle.BusinessAnnualRenewal, c.Paddle.EnterpriseAnnual, c.Paddle.EnterpriseAnnualRenewal} {
			if price == "" {
				continue
			}
			if seen[price] || !strings.HasPrefix(price, "pri_") {
				return c, fmt.Errorf("sandbox price IDs must be distinct and start with pri_")
			}
			seen[price] = true
		}
		c.Paddle.Coupon = os.Getenv("PADDLE_SANDBOX_COUPON")
		c.Paddle.Discount = os.Getenv("PADDLE_SANDBOX_DISCOUNT_ID")
		if c.Paddle.Key == "" || !strings.HasPrefix(c.Paddle.Price, "pri_") {
			return c, fmt.Errorf("sandbox billing requires API key and price ID")
		}
	}
	c.Tracing = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != ""
	c.MetricsToken = os.Getenv("GO_API_METRICS_TOKEN")
	if key := os.Getenv("GO_API_MFA_KEY"); key != "" {
		decoded, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 {
			return c, fmt.Errorf("GO_API_MFA_KEY must encode 32 bytes in base64")
		}
		c.MFAKey = decoded
	}
	if key := os.Getenv("GO_API_PREVIOUS_MFA_KEY"); key != "" {
		decoded, e := base64.StdEncoding.DecodeString(key)
		if e != nil || len(decoded) != 32 || len(c.MFAKey) != 32 {
			return c, fmt.Errorf("MFA rotation requires two 32-byte keys")
		}
		c.PreviousMFAKey = decoded
	}
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	fs.IntVar(&c.Paddle.GraceDays, "grace-days", 3, "days after first missed renewal")
	fs.IntVar(&c.AuditDays, "audit-days", 0, "audit retention in days, zero retains indefinitely")
	fs.IntVar(&c.Workers, "workers", 4, "external worker concurrency (1-32)")
	fs.IntVar(&c.Port, "port", 4000, "HTTP port")
	fs.BoolVar(&c.DemoBilling, "demo-billing", false, "read local subscription fixtures in development")
	fs.StringVar(&c.Environment, "env", "development", "environment")
	fs.StringVar(&c.DB.DSN, "db-dsn", "", "database connection")
	fs.IntVar(&c.DB.MaxOpenConns, "db-max-open-conns", 25, "connection limit")
	fs.IntVar(&c.DB.MaxIdleConns, "db-max-idle-conns", 25, "idle connections")
	fs.StringVar(&c.DB.MaxIdleTime, "db-max-idle-time", "15m", "idle timeout")
	fs.Float64Var(&c.Limiter.RPS, "limiter-rps", 2, "requests per second")
	fs.IntVar(&c.Limiter.Burst, "limiter-burst", 4, "request burst")
	fs.BoolVar(&c.Limiter.Enabled, "limiter-enabled", true, "rate limit")
	fs.StringVar(&c.SMTP.Host, "smtp-host", "localhost", "SMTP host")
	fs.IntVar(&c.SMTP.Port, "smtp-port", 1025, "SMTP port")
	fs.StringVar(&c.SMTP.Username, "smtp-username", "", "SMTP user")
	fs.StringVar(&c.SMTP.Password, "smtp-password", "", "SMTP password")
	fs.StringVar(&c.SMTP.Sender, "smtp-sender", "CoreGoApi <no-reply@example.org>", "sender")
	fs.BoolVar(&c.AutoMigrate, "auto-migrate", true, "apply migrations on startup")
	var invalid error
	fs.VisitAll(func(f *flag.Flag) {
		key := strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if !strings.HasPrefix(key, "SMTP_") {
			key = "GO_API_" + key
		}
		if value, ok := os.LookupEnv(key); ok {
			if err := fs.Set(f.Name, value); err != nil {
				invalid = fmt.Errorf("invalid %s", key)
			}
		}
	})
	if invalid != nil {
		return c, invalid
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if c.Features["billing"] && c.Paddle.Secret == "" && c.Environment != "development" {
		return c, fmt.Errorf("sandbox billing requires a webhook secret outside development")
	}
	c.Home = os.Getenv("GO_API_HOME")
	if c.Home == "" {
		c.Home = "."
	}
	for _, origin := range strings.Split(os.Getenv("CORS_ORIGINS"), ",") {
		c.Origins = append(c.Origins, strings.TrimSpace(origin))
	}
	c.TrustedProxy = os.Getenv("TRUSTED_PROXY_IP")
	if c.TrustedProxy != "" {
		if _, err := netip.ParseAddr(c.TrustedProxy); err != nil {
			return c, fmt.Errorf("invalid TRUSTED_PROXY_IP")
		}
	}
	if c.DB.DSN == "" {
		return c, fmt.Errorf("missing GO_API_DB_DSN")
	}
	if c.Paddle.GraceDays < 0 || c.Paddle.GraceDays > 30 {
		return c, fmt.Errorf("invalid grace period")
	}
	if c.AuditDays < 0 || c.AuditDays > 36500 {
		return c, fmt.Errorf("invalid audit retention")
	}
	if c.Workers < 1 || c.Workers > 32 {
		return c, fmt.Errorf("invalid worker count")
	}
	if c.Port < 1 || c.Port > 65535 || c.SMTP.Port < 1 || c.SMTP.Port > 65535 {
		return c, fmt.Errorf("invalid port")
	}
	if c.Limiter.Burst < 1 || c.Limiter.RPS <= 0 {
		return c, fmt.Errorf("invalid rate limit")
	}
	if _, err := time.ParseDuration(c.DB.MaxIdleTime); err != nil {
		return c, err
	}
	return c, nil
}
