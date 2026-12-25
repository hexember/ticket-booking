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
		"APP_ENV":      "prod",
		"DATABASE_URL": "postgres://localhost:5432/someone_elses_db",
	} {
		env := validEnv()
		env[name] = value
		if _, err := load(env); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: error = %v", name, value, err)
		}
	}
}
