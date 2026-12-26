package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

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
	return c, errors.Join(errs...)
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
