// Command server is the ticket booking backend.
//
//	server                   run the HTTP server
//	server migrate up|down   change the database schema
//	server seed              add sample data
//	server sms-test 98...    send one real SMS
//	server loadtest N FILE   create N test users and save their cookies
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/api"
	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/booking"
	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
	"github.com/hexember/ticket-booking/ticket-apis/internal/live"
)

const (
	maxPostgresConns = 20
	shutdownTimeout  = 15 * time.Second
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))

	cfg, err := configFromEnv()
	if err != nil {
		return fmt.Errorf("bad configuration:\n%w", err)
	}
	if len(args) == 0 {
		return serve(ctx, cfg, log)
	}
	switch args[0] {
	case "migrate":
		return migrateCommand(cfg, args[1:])
	case "seed":
		return seedCommand(ctx, cfg)
	case "sms-test":
		return smsTestCommand(ctx, cfg, args[1:])
	case "loadtest":
		return loadTestCommand(ctx, cfg, args[1:])
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func openPostgres(ctx context.Context, cfg config) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL cannot be parsed")
	}
	pc.MaxConns = maxPostgresConns
	return pgxpool.NewWithConfig(ctx, pc)
}

func openRedis(cfg config) (*redis.Client, error) {
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, errors.New("REDIS_URL cannot be parsed")
	}
	opt.ContextTimeoutEnabled = true
	return redis.NewClient(opt), nil
}

func serve(ctx context.Context, cfg config, log *slog.Logger) error {
	pool, err := openPostgres(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	rdb, err := openRedis(cfg)
	if err != nil {
		return err
	}
	defer rdb.Close()

	var sms auth.SMSSender = auth.ConsoleSender{Log: log}
	if cfg.SMSProvider == "aakash" {
		sms = auth.NewAakashSender(cfg.AakashURL, cfg.AakashToken)
	}

	cat := catalog.New(pool)
	holds := hold.New(pool, rdb, cfg.RedisPrefix, log)
	bookings := booking.New(pool, holds, cat, log)

	// Background work stops after the last request, and before the clients
	// close.
	background, stopBackground := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer func() { stopBackground(); running.Wait() }()
	running.Go(func() { holds.Sweep(background, bookings.Exists) })

	hub := live.NewHub(rdb, cfg.RedisPrefix, log)
	defer hub.Close() // Shutdown does not know about WebSockets

	srv := &http.Server{
		Handler: api.New(api.Deps{
			Pool:           pool,
			Redis:          rdb,
			RedisPrefix:    cfg.RedisPrefix,
			Auth:           auth.New(pool, rdb, cfg.RedisPrefix, cfg.OTPHMACKey, sms),
			Holds:          holds,
			Live:           hub,
			Limits:         cfg.Limits,
			AllowedOrigins: cfg.AllowedOrigins,
			TrustedProxies: cfg.TrustedProxies,
			Catalog:        cat,
			Bookings:       bookings,
			Log:            log,
			Development:    cfg.development(),
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	log.Info("listening", "addr", ln.Addr().String(), "env", cfg.Env)

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// Stop taking requests and finish the open ones. The deferred calls then
	// close both clients.
	log.Info("shutting down")
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stopCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}
