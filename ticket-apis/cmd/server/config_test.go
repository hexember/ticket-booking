package main

import (
	"strings"
	"testing"
)

func validEnv() map[string]string {
	return map[string]string{
		"APP_ENV":         "development",
		"HTTP_ADDR":       ":8080",
		"ALLOWED_ORIGINS": "http://localhost:8080, http://localhost:5173",
		"DATABASE_URL":    "postgres://localhost:5432/ticket_booking_dev?sslmode=disable",
		"REDIS_URL":       "redis://localhost:6379/0",
		"REDIS_PREFIX":    "ticket_booking:",
		"SMS_PROVIDER":    "console",
		"AAKASH_SMS_URL":  "https://sms.example.test/send",
		"OTP_HMAC_KEY":    exampleHMACKey,
	}
}

func load(env map[string]string) (config, error) {
	return loadConfig(func(k string) string { return env[k] })
}

func TestConfigValid(t *testing.T) {
	c, err := load(validEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AllowedOrigins) != 2 || c.AllowedOrigins[1] != "http://localhost:5173" {
		t.Fatalf("origins = %q", c.AllowedOrigins)
	}
}

func TestConfigNamesEachMissingVariable(t *testing.T) {
	for name := range validEnv() {
		env := validEnv()
		delete(env, name)
		if _, err := load(env); err == nil || !strings.Contains(err.Error(), name+" is missing") {
			t.Errorf("without %s: error = %v", name, err)
		}
	}
}

func TestConfigRefusesBadValues(t *testing.T) {
	for name, value := range map[string]string{
		"APP_ENV":         "prod",
		"DATABASE_URL":    "postgres://localhost:5432/someone_elses_db",
		"SMS_PROVIDER":    "pigeon",
		"OTP_HMAC_KEY":    "short",
		"LIMIT_BROWSE":    "lots",
		"TRUSTED_PROXIES": "nearby",
	} {
		env := validEnv()
		env[name] = value
		if _, err := load(env); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: error = %v", name, value, err)
		}
	}
}

func TestConfigRefusesUnsafeSMSSettings(t *testing.T) {
	const strongKey = "0123456789abcdef0123456789abcdef"
	for name, tc := range map[string]struct {
		env  map[string]string
		want string // empty: must be accepted
	}{
		"console in production":        {map[string]string{"APP_ENV": "production", "OTP_HMAC_KEY": strongKey}, "SMS_PROVIDER=console"},
		"aakash without token":         {map[string]string{"SMS_PROVIDER": "aakash"}, "AAKASH_SMS_TOKEN is empty"},
		"example key in production":    {map[string]string{"APP_ENV": "production", "SMS_PROVIDER": "aakash", "AAKASH_SMS_TOKEN": "test"}, "OTP_HMAC_KEY"},
		"aakash in production is fine": {map[string]string{"APP_ENV": "production", "SMS_PROVIDER": "aakash", "AAKASH_SMS_TOKEN": "test", "OTP_HMAC_KEY": strongKey}, ""},
	} {
		env := validEnv()
		for k, v := range tc.env {
			env[k] = v
		}
		_, err := load(env)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConfigReadsLimits(t *testing.T) {
	env := validEnv()
	env["LIMIT_SEND_PHONE"] = "7/2m"
	c, err := load(env)
	if err != nil {
		t.Fatal(err)
	}
	if c.Limits.SendPhone.Count != 7 || c.Limits.SendPhone.Window.Minutes() != 2 || c.Limits.Browse.Count != 600 {
		t.Fatalf("%+v", c.Limits)
	}
}
