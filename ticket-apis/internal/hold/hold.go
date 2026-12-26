// Package hold gives people a few minutes alone with their seats. Redis
// decides, in one step per request. Postgres still has the last word when a
// booking is made.
package hold

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
)

const (
	MaxSeats = 6

	defaultTTL   = 10 * time.Minute
	defaultGrace = 30 * time.Second

	callTimeout = time.Second
	// noSeat keeps an empty booked list alive, so it has its expiry from the
	// start. No seat has this ID.
	noSeat = "-"
)

var (
	ErrNoHold     = errors.New("no hold")
	ErrConfirming = errors.New("a booking is being confirmed")
	ErrExpired    = errors.New("the hold has expired")

	//go:embed hold.lua
	holdLua string
	//go:embed release.lua
	releaseLua string
	//go:embed current.lua
	currentLua string
	//go:embed seatmap.lua
	seatmapLua string
	//go:embed sweep.lua
	sweepLua string
	//go:embed confirm_begin.lua
	confirmBeginLua string
	//go:embed confirm_finish.lua
	confirmFinishLua string

	holdScript    = redis.NewScript(holdLua)
	releaseScript = redis.NewScript(releaseLua)
	currentScript = redis.NewScript(currentLua)
	seatmapScript = redis.NewScript(seatmapLua)
	sweepScript   = redis.NewScript(sweepLua)

	confirmBeginScript  = redis.NewScript(confirmBeginLua)
	confirmFinishScript = redis.NewScript(confirmFinishLua)
)

// TakenError lists the seats someone else already has.
type TakenError struct{ SeatIDs []string }

func (e *TakenError) Error() string { return fmt.Sprintf("seats taken: %v", e.SeatIDs) }

// Hold is what the page needs to show seats as "mine" and count down.
type Hold struct {
	ID         string    `json:"hold_id"`
	SeatIDs    []string  `json:"seat_ids"`
	ExpiresAt  time.Time `json:"expires_at"`
	ServerTime time.Time `json:"server_time"`
}

// SeatStatus is the state of one show at one moment.
type SeatStatus struct {
	Seq    int64
	Booked map[string]bool
	Held   map[string]bool
}

type Service struct {
	TTL   time.Duration // how long a new hold lasts
	Grace time.Duration // the least time left once confirming begins

	pool   *pgxpool.Pool
	rdb    *redis.Client
	prefix string
	log    *slog.Logger

	mu      sync.Mutex
	loading map[int64]*bookedLoad
}

// bookedLoad lets requests share one Postgres query when they all find the
// same show missing from Redis.
type bookedLoad struct {
	done chan struct{}
	err  error
}

func New(pool *pgxpool.Pool, rdb *redis.Client, prefix string, log *slog.Logger) *Service {
	return &Service{
		TTL: defaultTTL, Grace: defaultGrace,
		pool: pool, rdb: rdb, prefix: prefix, log: log, loading: map[int64]*bookedLoad{},
	}
}

// Hold takes exactly these seats for the user, or none of them. Calling it
// again swaps seats but keeps the hold and its original end time.
func (s *Service) Hold(ctx context.Context, show catalog.Show, userID int64, seatIDs []string) (Hold, error) {
	args := []any{show.ID, userID, uuid.NewString(), s.TTL.Milliseconds()}
	for _, id := range seatIDs {
		args = append(args, id)
	}
	res, err := s.runWhenReady(ctx, show, holdScript, args)
	if err != nil {
		return Hold{}, fmt.Errorf("hold: %w", err)
	}
	switch res[0] {
	case "OK":
		return s.newHold(ctx, res[1].(string), seatIDs, res[2].(string))
	case "CONFIRMING":
		return Hold{}, ErrConfirming
	case "TAKEN":
		taken := &TakenError{}
		if err := json.Unmarshal([]byte(res[1].(string)), &taken.SeatIDs); err != nil {
			return Hold{}, err
		}
		return Hold{}, taken
	}
	return Hold{}, fmt.Errorf("hold: unexpected answer %v", res[0])
}

// Current returns the user's hold on a show, or ErrNoHold.
func (s *Service) Current(ctx context.Context, showID, userID int64) (Hold, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := currentScript.Run(ctx, s.rdb, []string{s.prefix}, showID, userID).StringSlice()
	if err != nil {
		return Hold{}, fmt.Errorf("current hold: %w", err)
	}
	if len(res) == 0 {
		return Hold{}, ErrNoHold
	}
	var seats []string
	if err := json.Unmarshal([]byte(res[1]), &seats); err != nil {
		return Hold{}, err
	}
	return s.newHold(ctx, res[0], seats, res[2])
}

// newHold reads the clock from Redis, which also set the end time. The two
// always agree, whichever Go server answers.
func (s *Service) newHold(ctx context.Context, id string, seatIDs []string, expiresMS string) (Hold, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	ms, err := strconv.ParseInt(expiresMS, 10, 64)
	if err != nil {
		return Hold{}, err
	}
	now, err := s.rdb.Time(ctx).Result()
	if err != nil {
		return Hold{}, err
	}
	return Hold{ID: id, SeatIDs: seatIDs, ExpiresAt: time.UnixMilli(ms).UTC(), ServerTime: now.UTC().Truncate(time.Millisecond)}, nil
}

// Release gives the user's seats back. Having no hold is not an error.
func (s *Service) Release(ctx context.Context, showID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := releaseScript.Run(ctx, s.rdb, []string{s.prefix}, showID, userID).Text()
	if err != nil {
		return fmt.Errorf("release: %w", err)
	}
	if res == "CONFIRMING" {
		return ErrConfirming
	}
	return nil
}

// SeatStatus reads which of the layout's seats are held or booked.
func (s *Service) SeatStatus(ctx context.Context, show catalog.Show, layout *catalog.Layout) (SeatStatus, error) {
	args := make([]any, 0, len(layout.Seats)+1)
	args = append(args, show.ID)
	for _, seat := range layout.Seats {
		args = append(args, seat.ID)
	}
	res, err := s.runWhenReady(ctx, show, seatmapScript, args)
	if err != nil {
		return SeatStatus{}, fmt.Errorf("seat map: %w", err)
	}
	seq, err := strconv.ParseInt(res[1].(string), 10, 64)
	if err != nil {
		return SeatStatus{}, err
	}
	return SeatStatus{Seq: seq, Booked: toSet(res[2]), Held: toSet(res[3])}, nil
}

func toSet(v any) map[string]bool {
	set := map[string]bool{}
	for _, id := range v.([]any) {
		set[id.(string)] = true
	}
	return set
}

// runWhenReady runs a script that needs the booked list. If the list is not
// in Redis, it loads the list and tries once more.
func (s *Service) runWhenReady(ctx context.Context, show catalog.Show, script *redis.Script, args []any) ([]any, error) {
	for try := 0; ; try++ {
		runCtx, cancel := context.WithTimeout(ctx, callTimeout)
		res, err := script.Run(runCtx, s.rdb, []string{s.prefix}, args...).Slice()
		cancel()
		if err != nil {
			return nil, err
		}
		if res[0] != "NOT_READY" {
			return res, nil
		}
		if try > 0 {
			return nil, errors.New("the booked list disappeared right after loading")
		}
		if err := s.shareLoad(ctx, show); err != nil {
			return nil, fmt.Errorf("load booked seats: %w", err)
		}
	}
}

func (s *Service) shareLoad(ctx context.Context, show catalog.Show) error {
	s.mu.Lock()
	l := s.loading[show.ID]
	if l == nil {
		l = &bookedLoad{done: make(chan struct{})}
		s.loading[show.ID] = l
		go func() {
			l.err = s.LoadBooked(context.WithoutCancel(ctx), show)
			s.mu.Lock()
			delete(s.loading, show.ID)
			s.mu.Unlock()
			close(l.done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-l.done:
		return l.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LoadBooked copies a show's booked seats from Postgres to Redis. It only
// ever adds, so a booking made at the same moment is not lost.
func (s *Service) LoadBooked(ctx context.Context, show catalog.Show) error {
	ctx, cancel := context.WithTimeout(ctx, 2*callTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT seat_id FROM booking_seats WHERE show_id = $1`, show.ID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	members := []any{noSeat}
	for _, id := range ids {
		members = append(members, id)
	}

	// Both keys end together, one day after the show starts. An older show
	// gets a minute, so its seat map can still be opened.
	until := show.StartsAt.Add(24 * time.Hour)
	if soonest := time.Now().Add(time.Minute); until.Before(soonest) {
		until = soonest
	}
	id := strconv.FormatInt(show.ID, 10)
	booked, ready := s.prefix+"booked:"+id, s.prefix+"booked_ready:"+id
	_, err = s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.SAdd(ctx, booked, members...)
		p.PExpireAt(ctx, booked, until)
		p.Set(ctx, ready, 1, 0)
		p.PExpireAt(ctx, ready, until)
		return nil
	})
	return err
}
