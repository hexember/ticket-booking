package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/api"
)

// exampleHMACKey is the value in .env.example, which everyone can read.
const exampleHMACKey = "development-only-key-change-in-production"

type config struct {
	Env            string
	HTTPAddr       string
	AllowedOrigins []string
	DatabaseURL    string
	RedisURL       string
	RedisPrefix    string
	SMSProvider    string
	AakashURL      string
	AakashToken    string
	OTPHMACKey     string
	TrustedProxies []netip.Prefix
	Limits         api.Limits
}

func (c config) development() bool { return c.Env == "development" }

func configFromEnv() (config, error) { return loadConfig(os.Getenv) }

// loadConfig reads every setting through getenv and reports all problems at
// once, so a new machine is not fixed one error at a time.
func loadConfig(getenv func(string) string) (config, error) {
	var errs []error
	need := func(name string) string {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is missing: set it in the environment or in .env (see .env.example)", name))
		}
		return v
	}
	c := config{
		Env:         need("APP_ENV"),
		HTTPAddr:    need("HTTP_ADDR"),
		DatabaseURL: need("DATABASE_URL"),
		RedisURL:    need("REDIS_URL"),
		RedisPrefix: need("REDIS_PREFIX"),
		SMSProvider: need("SMS_PROVIDER"),
		AakashURL:   need("AAKASH_SMS_URL"),
		AakashToken: strings.TrimSpace(getenv("AAKASH_SMS_TOKEN")),
		OTPHMACKey:  need("OTP_HMAC_KEY"),
		Limits:      api.DefaultLimits,
	}
	for o := range strings.SplitSeq(need("ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.AllowedOrigins = append(c.AllowedOrigins, o)
		}
	}
	if c.Env != "" && c.Env != "development" && c.Env != "production" {
		errs = append(errs, fmt.Errorf("APP_ENV must be development or production, not %q", c.Env))
	}
	if c.DatabaseURL != "" {
		if err := checkDatabaseName(c.DatabaseURL); err != nil {
			errs = append(errs, err)
		}
	}
	switch c.SMSProvider {
	case "", "console", "aakash":
	default:
		errs = append(errs, fmt.Errorf("SMS_PROVIDER must be console or aakash, not %q", c.SMSProvider))
	}
	if c.SMSProvider == "console" && c.Env == "production" {
		errs = append(errs, errors.New("SMS_PROVIDER=console prints login codes to the log, so it cannot run when APP_ENV=production"))
	}
	if c.SMSProvider == "aakash" && c.AakashToken == "" {
		errs = append(errs, errors.New("AAKASH_SMS_TOKEN is empty, and SMS_PROVIDER=aakash needs it"))
	}
	if c.OTPHMACKey != "" && len(c.OTPHMACKey) < 32 {
		errs = append(errs, errors.New("OTP_HMAC_KEY must have at least 32 characters"))
	}
	if c.Env == "production" && c.OTPHMACKey == exampleHMACKey {
		errs = append(errs, errors.New("OTP_HMAC_KEY is still the example value: set a random one"))
	}
	for p := range strings.SplitSeq(getenv("TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES must be a list like 10.0.0.0/8, not %q", p))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, prefix)
	}
	for name, l := range map[string]*api.Limit{
		"LIMIT_SEND_PHONE": &c.Limits.SendPhone,
		"LIMIT_SEND_IP":    &c.Limits.SendIP,
		"LIMIT_VERIFY_IP":  &c.Limits.VerifyIP,
		"LIMIT_BROWSE":     &c.Limits.Browse,
		"LIMIT_HOLD":       &c.Limits.Hold,
		"LIMIT_CONFIRM":    &c.Limits.Confirm,
	} {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			if err := parseLimit(v, l); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			}
		}
	}
	return c, errors.Join(errs...)
}

// parseLimit reads a limit such as 3/10m: three requests per ten minutes.
func parseLimit(v string, l *api.Limit) error {
	count, window, _ := strings.Cut(v, "/")
	n, err1 := strconv.Atoi(count)
	d, err2 := time.ParseDuration(window)
	if err1 != nil || err2 != nil || n < 1 || d < time.Second {
		return fmt.Errorf("must look like 3/10m, not %q", v)
	}
	*l = api.Limit{Count: n, Window: d}
	return nil
}

// checkDatabaseName keeps this program away from other projects' databases on
// the same Postgres server.
func checkDatabaseName(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("DATABASE_URL is not a valid URL") // err could quote a password
	}
	if !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "ticket_booking_") {
		return errors.New("DATABASE_URL must name a database that starts with ticket_booking_")
	}
	return nil
}
