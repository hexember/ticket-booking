package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
)

func seedCommand(ctx context.Context, cfg config) error {
	if !cfg.development() {
		return errors.New("seed adds made-up events, so it runs only when APP_ENV=development")
	}
	pool, err := openPostgres(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := catalog.Seed(ctx, pool, time.Now()); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	fmt.Println("seed: done")
	return nil
}
