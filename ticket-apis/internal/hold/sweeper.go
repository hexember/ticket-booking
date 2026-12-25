package hold

import (
	"context"
	"time"
)

const sweepEvery = time.Second

// Sweep announces freed seats once a second until ctx ends. Redis tells
// nobody when a timer runs out, so every Go server does this.
func (s *Service) Sweep(ctx context.Context) {
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.sweepOnce(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("sweep failed", "err", err)
			}
		}
	}
}

func (s *Service) sweepOnce(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return sweepScript.Run(ctx, s.rdb, []string{s.prefix}).Err()
}
