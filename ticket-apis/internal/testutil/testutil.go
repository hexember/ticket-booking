// Package testutil connects tests to the real test Postgres and Redis.
package testutil

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/migrations"
)

// Env is a test database holding only the seed data, and an empty Redis database.
type Env struct {
	DatabaseURL string
	Pool        *pgxpool.Pool
	Redis       *redis.Client
	Prefix      string
}

// Setup refuses to run against anything but the test databases, because it
// wipes them.
func Setup(t testing.TB) Env {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	databaseURL := need(t, "TEST_DATABASE_URL")
	pc, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL cannot be parsed")
	}
	name := pc.ConnConfig.Database
	if !strings.HasPrefix(name, "ticket_booking_") || !strings.HasSuffix(name, "_test") {
		t.Fatalf("refusing to run: tests wipe the database, and %q is not named ticket_booking_..._test", name)
	}
	pc.MaxConns = 20
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := migrations.Up(databaseURL); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users, events, venues, layouts, price_groups, seats, shows, bookings, booking_seats RESTART IDENTITY`); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Seed(ctx, pool, time.Now()); err != nil {
		t.Fatal(err)
	}

	opt, err := redis.ParseURL(need(t, "TEST_REDIS_URL"))
	if err != nil {
		t.Fatal("TEST_REDIS_URL cannot be parsed")
	}
	if opt.DB != 1 {
		t.Fatalf("refusing to run: tests flush Redis database 1 only, and TEST_REDIS_URL names %d", opt.DB)
	}
	opt.ContextTimeoutEnabled = true
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { rdb.Close() })

	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	return Env{DatabaseURL: databaseURL, Pool: pool, Redis: rdb, Prefix: need(t, "TEST_REDIS_PREFIX")}
}

func need(t testing.TB, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Fatalf("%s is not set: run the tests with make test", name)
	}
	return v
}

// Inbox is an SMS provider that keeps messages instead of sending them.
type Inbox struct {
	Fail error // returned by Send if set

	mu   sync.Mutex
	text string
}

func (i *Inbox) Send(_ context.Context, _, text string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.text = text
	return i.Fail
}

// LastCode returns the code in the newest message.
func (i *Inbox) LastCode(t testing.TB) string {
	t.Helper()
	i.mu.Lock()
	defer i.mu.Unlock()
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(i.text)
	if code == "" {
		t.Fatalf("no code in %q", i.text)
	}
	return code
}
