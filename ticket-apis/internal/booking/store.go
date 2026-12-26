package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	writeTimeout = 2 * time.Second
	readTimeout  = time.Second
)

// One error for each named constraint in the schema.
var (
	errSeatTaken = errors.New("one_booking_per_seat violated")
	errKeyUsed   = errors.New("bookings_idem_once violated")
	errHoldUsed  = errors.New("bookings_hold_once violated")
)

// record is a booking as Postgres stores it.
type record struct {
	ID        int64
	ShowID    int64
	HoldID    string
	Key       string
	CreatedAt time.Time
	SeatIDs   []int64
	Prices    []int // US cents, in the order of SeatIDs
}

// insert writes the booking and its seats in one transaction. This is the
// place that decides, for good, who gets a seat.
func (s *Service) insert(ctx context.Context, userID, showID, layoutID int64, holdID, key string, seatIDs []int64) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO bookings (user_id, show_id, hold_id, idempotency_key)
			VALUES ($1, $2, $3, $4) RETURNING id`, userID, showID, holdID, key).Scan(&id)
		if err != nil {
			return err
		}
		// In order of seat_id, so two bookings can never deadlock.
		// Each seat keeps the price it was booked at.
		tag, err := tx.Exec(ctx, `
			INSERT INTO booking_seats (booking_id, show_id, layout_id, seat_id, price_cents)
			SELECT $1, $2, $3, s.id, g.price_cents
			FROM seats s JOIN price_groups g ON g.id = s.price_group_id
			WHERE s.id = ANY ($4) AND s.layout_id = $3 ORDER BY s.id`,
			id, showID, layoutID, seatIDs)
		if err == nil && tag.RowsAffected() != int64(len(seatIDs)) {
			return errors.New("a held seat is not in the layout")
		}
		return err
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "one_booking_per_seat":
			return errSeatTaken
		case "bookings_idem_once":
			return errKeyUsed
		case "bookings_hold_once":
			return errHoldUsed
		}
	}
	if err != nil {
		return fmt.Errorf("save booking: %w", err)
	}
	return nil
}

const selectRecord = `
	SELECT b.id, b.show_id, b.hold_id::text, b.idempotency_key::text, b.created_at,
	       ARRAY(SELECT seat_id FROM booking_seats WHERE booking_id = b.id ORDER BY seat_id),
	       ARRAY(SELECT price_cents FROM booking_seats WHERE booking_id = b.id ORDER BY seat_id)
	FROM bookings b `

func (s *Service) query(ctx context.Context, where string, args ...any) ([]record, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, selectRecord+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read bookings: %w", err)
	}
	recs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[record])
	if err != nil {
		return nil, fmt.Errorf("read bookings: %w", err)
	}
	return recs, nil
}

// find looks for a booking this user already made with this key or hold.
func (s *Service) find(ctx context.Context, userID int64, holdID, key string) (rec record, found bool, err error) {
	recs, err := s.query(ctx, `WHERE b.user_id = $1 AND (b.idempotency_key = $2 OR b.hold_id = $3)`, userID, key, holdID)
	if err != nil {
		return record{}, false, err
	}
	for _, r := range recs {
		if r.HoldID != holdID {
			return record{}, false, ErrKeyReused
		}
		rec, found = r, true
	}
	return rec, found, nil
}

// takenAmong returns which of these seats are booked.
func (s *Service) takenAmong(ctx context.Context, showID int64, seatIDs []int64) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seat_id::text FROM booking_seats
		WHERE show_id = $1 AND seat_id = ANY ($2) ORDER BY seat_id`, showID, seatIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Exists tells the sweeper whether a hold became a booking.
func (s *Service) Exists(ctx context.Context, holdID string) (ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bookings WHERE hold_id = $1)`, holdID).Scan(&ok)
	return ok, err
}
