package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

// loadTestPhones is what every load-test user's made-up number starts with.
// Six digits follow. Only these users' bookings are ever deleted.
const loadTestPhones = "+9779600"

// loadTestCommand prepares a load test: it creates users and sessions, and
// frees every seat that earlier load tests took.
func loadTestCommand(ctx context.Context, cfg config, args []string) error {
	if !cfg.development() {
		return errors.New("loadtest creates logins and deletes bookings, so it runs only when APP_ENV=development")
	}
	if len(args) != 2 {
		return errors.New("usage: server loadtest <users> <sessions.json>")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > 1_000_000 {
		return errors.New("the number of users must be between 1 and 1000000")
	}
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

	// Users.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (phone)
		SELECT $1 || lpad(i::text, 6, '0') FROM generate_series(0, $2::int - 1) i
		ON CONFLICT DO NOTHING`, loadTestPhones, n); err != nil {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT id FROM users WHERE phone LIKE $1 || '%' ORDER BY phone`, loadTestPhones)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	isTestUser := map[string]bool{}
	for _, id := range users {
		isTestUser[strconv.FormatInt(id, 10)] = true
	}

	// Seats they still hold.
	holds := hold.New(pool, rdb, cfg.RedisPrefix, slog.New(slog.DiscardHandler))
	it := rdb.Scan(ctx, 0, cfg.RedisPrefix+"hold:*", 1000).Iterator()
	for it.Next(ctx) {
		v, err := rdb.HMGet(ctx, it.Val(), "user", "show").Result()
		if err != nil {
			return err
		}
		user, _ := v[0].(string)
		show, _ := v[1].(string)
		if !isTestUser[user] {
			continue
		}
		userID, _ := strconv.ParseInt(user, 10, 64)
		showID, _ := strconv.ParseInt(show, 10, 64)
		if err := holds.Release(ctx, showID, userID); err != nil && !errors.Is(err, hold.ErrConfirming) {
			return err
		}
	}
	if err := it.Err(); err != nil {
		return err
	}

	// Seats they booked. Redis then loads the booked lists again by itself.
	rows, err = pool.Query(ctx, `
		WITH mine AS (SELECT id FROM bookings WHERE user_id = ANY ($1)),
		     gone AS (DELETE FROM booking_seats WHERE booking_id IN (SELECT id FROM mine) RETURNING show_id)
		SELECT DISTINCT show_id FROM gone`, users)
	if err != nil {
		return err
	}
	shows, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, `DELETE FROM bookings WHERE user_id = ANY ($1)`, users); err != nil {
		return err
	}
	for _, id := range shows {
		show := strconv.FormatInt(id, 10)
		if err := rdb.Del(ctx, cfg.RedisPrefix+"booked_ready:"+show, cfg.RedisPrefix+"booked:"+show).Err(); err != nil {
			return err
		}
	}

	// Sessions.
	logins := auth.New(pool, rdb, cfg.RedisPrefix, cfg.OTPHMACKey, nil)
	tokens := make([]string, 0, n)
	for _, id := range users[:min(n, len(users))] {
		token, err := logins.OpenSession(ctx, id)
		if err != nil {
			return err
		}
		tokens = append(tokens, token)
	}
	out, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	if err := os.WriteFile(args[1], out, 0o600); err != nil { // these are logins
		return err
	}
	fmt.Printf("loadtest: %d users ready, %d shows cleared\n", len(tokens), len(shows))
	return nil
}
