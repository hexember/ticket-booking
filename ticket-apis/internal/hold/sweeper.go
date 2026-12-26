package hold

import (
	"context"
	"fmt"
	"time"
)

const sweepEvery = time.Second

// Sweep announces freed seats once a second until ctx ends. Redis tells
// nobody when a timer runs out, so every Go server does this.
//
// It also settles holds that ended while a booking was being confirmed, for
// example because a server died. isBooked asks Postgres how that went.
func (s *Service) Sweep(ctx context.Context, isBooked func(ctx context.Context, holdID string) (bool, error)) {
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.sweepOnce(ctx, isBooked); err != nil && ctx.Err() == nil {
				s.log.Error("sweep failed", "err", err)
			}
		}
	}
}

func (s *Service) sweepOnce(ctx context.Context, isBooked func(context.Context, string) (bool, error)) error {
	runCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	unsure, err := sweepScript.Run(runCtx, s.rdb, []string{s.prefix}).StringSlice()
	if err != nil {
		return err
	}
	for _, id := range unsure {
		booked, err := isBooked(ctx, id)
		if err != nil {
			return fmt.Errorf("settle hold %s: %w", id, err) // the next sweep tries again
		}
		if err := s.ConfirmFinish(ctx, id, booked); err != nil {
			return err
		}
		s.log.Info("settled a hold that ended while confirming", "hold", id, "booked", booked)
	}
	return nil
}
