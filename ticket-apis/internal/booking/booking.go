// Package booking turns a hold into a booking, exactly once.
package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

// ErrKeyReused means the idempotency key already belongs to another hold.
var ErrKeyReused = errors.New("the idempotency key was used for a different hold")

type Booking struct {
	ID        int64          `json:"id,string"`
	HoldID    string         `json:"hold_id"`
	CreatedAt time.Time      `json:"created_at"`
	Show      catalog.Show   `json:"show"`
	Seats     []catalog.Seat `json:"seats"`
}

type Service struct {
	pool    *pgxpool.Pool
	holds   *hold.Service
	catalog *catalog.Catalog
	log     *slog.Logger

	afterCommit func() // set by a test that kills the server at this point
}

func New(pool *pgxpool.Pool, holds *hold.Service, cat *catalog.Catalog, log *slog.Logger) *Service {
	return &Service{pool: pool, holds: holds, catalog: cat, log: log, afterCommit: func() {}}
}

// Confirm books the seats of a hold. The step numbers are those of section 6,
// step 4 of the plan. created is false if the booking was already there.
//
// Errors: ErrKeyReused, hold.ErrExpired, *hold.TakenError. After any other
// error the outcome is unknown, and the caller retries with the same key.
func (s *Service) Confirm(ctx context.Context, userID int64, holdID, key string) (b Booking, created bool, err error) {
	// Finish what we start, even if the browser leaves. Every step below has
	// its own time limit.
	ctx = context.WithoutCancel(ctx)

	// 1. Already booked? Look first, because after a success the hold is gone.
	if rec, found, err := s.find(ctx, userID, holdID, key); err != nil {
		return Booking{}, false, err
	} else if found {
		return s.finished(ctx, rec)
	}

	// 2. Are the seats still theirs? This also stops the timer from ending
	// in the middle of the write.
	showID, seatIDs, err := s.holds.ConfirmBegin(ctx, holdID, userID)
	if errors.Is(err, hold.ErrExpired) {
		// A twin of this request may have finished since step 1.
		if rec, found, findErr := s.find(ctx, userID, holdID, key); findErr != nil {
			return Booking{}, false, findErr
		} else if found {
			return s.finished(ctx, rec)
		}
	}
	if err != nil {
		return Booking{}, false, err
	}
	show, err := s.catalog.Show(ctx, showID)
	if err != nil {
		return Booking{}, false, err
	}
	ids, err := toInts(seatIDs)
	if err != nil {
		return Booking{}, false, err
	}

	// 3. The booking and its seats, in one transaction.
	err = s.insert(ctx, userID, showID, show.LayoutID, holdID, key, ids)
	switch {
	case err == nil:
		s.afterCommit()

	case errors.Is(err, errSeatTaken):
		// 5. Postgres knows better than Redis.
		return Booking{}, false, s.seatTaken(ctx, show, userID, holdID, ids)

	case errors.Is(err, errKeyUsed), errors.Is(err, errHoldUsed):
		// 6. The same request ran twice at once. Return the one that won.
		rec, found, err := s.find(ctx, userID, holdID, key)
		if errors.Is(err, ErrKeyReused) {
			return Booking{}, false, errors.Join(err, s.holds.ConfirmFinish(ctx, holdID, false))
		}
		if err != nil {
			return Booking{}, false, err
		}
		if !found {
			return Booking{}, false, errors.New("the booking that won cannot be found")
		}
		return s.finished(ctx, rec)

	default:
		// 7. Do not guess. The retry finds out what happened.
		return Booking{}, false, err
	}

	rec, found, err := s.find(ctx, userID, holdID, key)
	if err != nil || !found {
		return Booking{}, false, errors.Join(errors.New("the new booking cannot be read"), err)
	}
	b, _, err = s.finished(ctx, rec) // 4
	return b, true, err
}

// finished marks the seats as booked in Redis, which turns them red on every
// screen. If that fails the booking still stands, and the sweeper repairs it.
func (s *Service) finished(ctx context.Context, rec record) (Booking, bool, error) {
	if err := s.holds.ConfirmFinish(ctx, rec.HoldID, true); err != nil {
		s.log.Error("booked, but Redis does not know yet", "booking", rec.ID, "err", err)
	}
	b, err := s.view(ctx, rec)
	return b, false, err
}

func (s *Service) seatTaken(ctx context.Context, show catalog.Show, userID int64, holdID string, seatIDs []int64) error {
	taken, err := s.takenAmong(ctx, show.ID, seatIDs)
	if err != nil {
		return fmt.Errorf("find taken seats: %w", err)
	}
	if err := s.holds.LoadBooked(ctx, show); err != nil {
		return fmt.Errorf("reload booked seats: %w", err)
	}
	if err := s.holds.ConfirmFinish(ctx, holdID, false); err != nil {
		return err
	}
	if err := s.holds.Release(ctx, show.ID, userID); err != nil {
		return err
	}
	return &hold.TakenError{SeatIDs: taken}
}

// List returns the user's bookings, newest first.
func (s *Service) List(ctx context.Context, userID int64) ([]Booking, error) {
	recs, err := s.query(ctx, `WHERE b.user_id = $1 ORDER BY b.created_at DESC, b.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(recs))
	for _, rec := range recs {
		b, err := s.view(ctx, rec)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, rec record) (Booking, error) {
	show, err := s.catalog.Show(ctx, rec.ShowID)
	if err != nil {
		return Booking{}, err
	}
	layout, err := s.catalog.Layout(ctx, show.LayoutID)
	if err != nil {
		return Booking{}, err
	}
	b := Booking{ID: rec.ID, HoldID: rec.HoldID, CreatedAt: rec.CreatedAt.UTC(), Show: show}
	for i, id := range rec.SeatIDs {
		seat, ok := layout.Seat(strconv.FormatInt(id, 10))
		if !ok {
			return Booking{}, fmt.Errorf("booking %d: seat %d is not in its layout", rec.ID, id)
		}
		seat.PriceCents = rec.Prices[i]
		b.Seats = append(b.Seats, seat)
	}
	return b, nil
}

func toInts(ids []string) ([]int64, error) {
	out := make([]int64, len(ids))
	for i, id := range ids {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}
