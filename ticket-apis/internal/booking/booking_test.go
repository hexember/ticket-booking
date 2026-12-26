package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

type fixture struct {
	*Service
	env    testutil.Env
	show   catalog.Show
	layout *catalog.Layout
}

func newFixture(ctx context.Context, env testutil.Env) (fixture, error) {
	log := slog.New(slog.DiscardHandler)
	cat := catalog.New(env.Pool)
	show, err := cat.Show(ctx, 1)
	if err != nil {
		return fixture{}, err
	}
	layout, err := cat.Layout(ctx, show.LayoutID)
	s := New(env.Pool, hold.New(env.Pool, env.Redis, env.Prefix, log), cat, log)
	return fixture{s, env, show, layout}, err
}

// setup makes users 1 to n.
func setup(t *testing.T, users int) fixture {
	t.Helper()
	env := testutil.Setup(t)
	if _, err := env.Pool.Exec(t.Context(),
		`INSERT INTO users (phone) SELECT '+97798' || lpad(n::text, 8, '0') FROM generate_series(1, $1::int) n`, users); err != nil {
		t.Fatal(err)
	}
	f, err := newFixture(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) seat(i int) string { return fmt.Sprint(f.layout.Seats[i].ID) }

func (f fixture) mustHold(t *testing.T, user int64, seats ...string) hold.Hold {
	t.Helper()
	h, err := f.holds.Hold(t.Context(), f.show, user, seats)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (f fixture) status(t *testing.T) hold.SeatStatus {
	t.Helper()
	st, err := f.holds.SeatStatus(t.Context(), f.show, f.layout)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// counts returns booked seats, different booked seats, and bookings.
func (f fixture) counts(t *testing.T) (seats, distinct, bookings int) {
	t.Helper()
	err := f.pool.QueryRow(t.Context(), `
		SELECT count(*), count(DISTINCT seat_id), (SELECT count(*) FROM bookings)
		FROM booking_seats WHERE show_id = 1`).Scan(&seats, &distinct, &bookings)
	if err != nil {
		t.Fatal(err)
	}
	return seats, distinct, bookings
}

// fight lets users hold and book random seats until none are left. It
// returns how many bookings the users were told they had.
func (f fixture) fight(t *testing.T, users int) int64 {
	var told atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for user := range int64(users) {
		wg.Go(func() {
			<-start
			for _, i := range rand.Perm(len(f.layout.Seats)) {
				h, err := f.holds.Hold(t.Context(), f.show, user+1, []string{f.seat(i)})
				var taken *hold.TakenError
				if errors.As(err, &taken) {
					continue
				}
				if err != nil {
					t.Errorf("hold: %v", err)
					return
				}
				_, created, err := f.Confirm(t.Context(), user+1, h.ID, uuid.NewString())
				if errors.As(err, &taken) || errors.Is(err, hold.ErrExpired) {
					continue
				}
				if err != nil {
					t.Errorf("confirm: %v", err)
					return
				}
				if created {
					told.Add(1)
				}
				return
			}
		})
	}
	close(start)
	wg.Wait()
	return told.Load()
}

// Phase 5 "done when": 3,000 users fight for 100 seats.
func Test3000UsersFor100Seats(t *testing.T) {
	f := setup(t, 3000)
	told := f.fight(t, 3000)
	seats, distinct, bookings := f.counts(t)
	t.Logf("seats booked: %d, different seats: %d, bookings: %d, users told yes: %d", seats, distinct, bookings, told)
	if seats != 100 || distinct != 100 || bookings != 100 || told != 100 {
		t.Fatal("want 100 of each")
	}
	if st := f.status(t); len(st.Held) != 0 || len(st.Booked) != 101 { // and the "-" entry
		t.Fatalf("Redis: %d held, %d booked", len(st.Held), len(st.Booked)-1)
	}
}

// The same fight while Redis loses everything, again and again. Holds are
// lost, but Postgres still sells each seat once.
func TestRedisLosesEverythingDuringTheFight(t *testing.T) {
	f := setup(t, 1000)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
				f.env.Redis.FlushDB(t.Context()) // database 1, checked by testutil
			}
		}
	})
	// A flush can hit between loading the booked list and using it, which
	// is a 503 for that user. That is allowed here; selling twice is not.
	var told atomic.Int64
	var users sync.WaitGroup
	for user := range int64(1000) {
		users.Go(func() {
			for _, i := range rand.Perm(len(f.layout.Seats)) {
				h, err := f.holds.Hold(t.Context(), f.show, user+1, []string{f.seat(i)})
				if err != nil {
					continue
				}
				if _, created, err := f.Confirm(t.Context(), user+1, h.ID, uuid.NewString()); err == nil && created {
					told.Add(1)
					return
				}
			}
		})
	}
	users.Wait()
	close(done)
	wg.Wait()
	seats, distinct, bookings := f.counts(t)
	t.Logf("seats booked: %d, different seats: %d, bookings: %d, users told yes: %d", seats, distinct, bookings, told.Load())
	if seats != distinct || seats != bookings || int64(bookings) < told.Load() || seats == 0 {
		t.Fatal("the numbers do not agree")
	}
}

// Phase 5 "done when": the same request 20 times at once makes one booking.
func TestSameRequest20TimesAtOnce(t *testing.T) {
	f := setup(t, 1)
	for round := range 10 { // the race differs every time
		h := f.mustHold(t, 1, f.seat(2*round), f.seat(2*round+1))
		key := uuid.NewString()
		var created atomic.Int64
		var ids sync.Map
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 20 {
			wg.Go(func() {
				<-start
				b, isNew, err := f.Confirm(t.Context(), 1, h.ID, key)
				if err != nil {
					t.Errorf("confirm: %v", err)
					return
				}
				if isNew {
					created.Add(1)
				}
				ids.Store(b.ID, true)
			})
		}
		close(start)
		wg.Wait()
		different := 0
		ids.Range(func(any, any) bool { different++; return true })
		if _, _, bookings := f.counts(t); bookings != round+1 || created.Load() != 1 || different != 1 {
			t.Fatalf("round %d: %d bookings, %d told it was new, %d different IDs", round, bookings, created.Load(), different)
		}
	}
	_, _, bookings := f.counts(t)
	t.Logf("10 rounds of 20 equal requests made %d bookings", bookings)
}

func TestKeyReusedForAnotherHold(t *testing.T) {
	f := setup(t, 1)
	key := uuid.NewString()
	h := f.mustHold(t, 1, f.seat(0))
	if _, _, err := f.Confirm(t.Context(), 1, h.ID, key); err != nil {
		t.Fatal(err)
	}
	h2 := f.mustHold(t, 1, f.seat(1))
	if _, _, err := f.Confirm(t.Context(), 1, h2.ID, key); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("err = %v", err)
	}
	// The same hold with a new key is the same booking.
	if b, created, err := f.Confirm(t.Context(), 1, h.ID, uuid.NewString()); err != nil || created || b.HoldID != h.ID {
		t.Fatalf("%+v, %v, %v", b, created, err)
	}
}

func TestExpiredOrForeignHold(t *testing.T) {
	f := setup(t, 2)
	h := f.mustHold(t, 1, f.seat(0))
	if _, _, err := f.Confirm(t.Context(), 2, h.ID, uuid.NewString()); !errors.Is(err, hold.ErrExpired) {
		t.Errorf("someone else's hold: %v", err)
	}
	f.holds.TTL = 50 * time.Millisecond
	h = f.mustHold(t, 2, f.seat(1))
	time.Sleep(100 * time.Millisecond)
	if _, _, err := f.Confirm(t.Context(), 2, h.ID, uuid.NewString()); !errors.Is(err, hold.ErrExpired) {
		t.Errorf("expired hold: %v", err)
	}
}

// Section 6, step 4.5: Postgres knows about a booking that Redis does not.
func TestLastWall(t *testing.T) {
	f := setup(t, 2)
	h := f.mustHold(t, 1, f.seat(0), f.seat(1))
	ids, _ := toInts([]string{f.seat(1)})
	if err := f.insert(t.Context(), 2, 1, f.show.LayoutID, uuid.NewString(), uuid.NewString(), ids); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.Confirm(t.Context(), 1, h.ID, uuid.NewString())
	var taken *hold.TakenError
	if !errors.As(err, &taken) || len(taken.SeatIDs) != 1 || taken.SeatIDs[0] != f.seat(1) {
		t.Fatalf("err = %v", err)
	}
	if st := f.status(t); len(st.Held) != 0 || !st.Booked[f.seat(1)] || st.Booked[f.seat(0)] {
		t.Fatalf("status = %+v", st)
	}
	if _, _, bookings := f.counts(t); bookings != 1 {
		t.Fatalf("%d bookings: the failed one was not rolled back", bookings)
	}
}

func TestListNewestFirst(t *testing.T) {
	f := setup(t, 2)
	for i := range 3 {
		h := f.mustHold(t, 1, f.seat(i))
		if _, _, err := f.Confirm(t.Context(), 1, h.ID, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.List(t.Context(), 1)
	if err != nil || len(got) != 3 || got[0].Seats[0] != f.layout.Seats[2] || got[2].Seats[0] != f.layout.Seats[0] {
		t.Fatalf("%+v, %v", got, err)
	}
	if other, err := f.List(t.Context(), 2); err != nil || other == nil || len(other) != 0 {
		t.Fatalf("someone else's list: %+v, %v", other, err)
	}
}

// Phase 5 "done when": kill the server between commit and confirm_finish.
// A second process makes the booking and kills itself, with SIGKILL, right
// after Postgres has committed.
func TestKilledBetweenCommitAndFinish(t *testing.T) {
	f := setup(t, 1)
	f.holds.TTL = time.Second
	h := f.mustHold(t, 1, f.seat(0))

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperDiesAfterCommit$")
	cmd.Env = append(os.Environ(), "DIE_AFTER_COMMIT_HOLD="+h.ID)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("the helper was not killed: %v\n%s", err, out)
	}
	if _, _, bookings := f.counts(t); bookings != 1 {
		t.Fatalf("%d bookings after the kill, want 1", bookings)
	}
	if st := f.status(t); st.Booked[f.seat(0)] || !st.Held[f.seat(0)] {
		t.Fatalf("right after the kill the seat should still be held: %+v", st)
	}

	// Another server's sweeper settles it.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.holds.Sweep(ctx, f.Exists)
	start := time.Now()
	for !f.status(t).Booked[f.seat(0)] {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the seat never turned booked")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("shown as booked %v after the kill", time.Since(start).Round(100*time.Millisecond))
}

func TestHelperDiesAfterCommit(t *testing.T) {
	holdID := os.Getenv("DIE_AFTER_COMMIT_HOLD")
	if holdID == "" {
		t.Skip("only runs as a second process of TestKilledBetweenCommitAndFinish")
	}
	// testutil.Setup would wipe the parent's data, so connect by hand.
	pool, err := pgxpool.New(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	opt, err := redis.ParseURL(os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := newFixture(t.Context(), testutil.Env{Pool: pool, Redis: redis.NewClient(opt), Prefix: os.Getenv("TEST_REDIS_PREFIX")})
	if err != nil {
		t.Fatal(err)
	}
	f.holds.Grace = 2 * time.Second // instead of 30, to keep the test short
	f.afterCommit = func() {
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
	_, _, err = f.Confirm(t.Context(), 1, holdID, uuid.NewString())
	t.Fatalf("still alive: %v", err)
}

// A hold that never reached Postgres is given back.
func TestSweeperFreesAFailedConfirm(t *testing.T) {
	f := setup(t, 1)
	f.holds.TTL, f.holds.Grace = 300*time.Millisecond, 300*time.Millisecond
	h := f.mustHold(t, 1, f.seat(0))
	if _, _, err := f.holds.ConfirmBegin(t.Context(), h.ID, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.holds.Sweep(ctx, f.Exists)
	time.Sleep(3500 * time.Millisecond)
	if n := f.env.Redis.Exists(t.Context(), f.env.Prefix+"hold:"+h.ID).Val(); n != 0 {
		t.Fatal("the hold record is still there")
	}
	if st := f.status(t); len(st.Held) != 0 || st.Booked[f.seat(0)] || st.Seq != 2 {
		t.Fatalf("status = %+v", st)
	}
}

// A ticket keeps the price it was booked at.
func TestLaterPriceChangeLeavesTicketsAlone(t *testing.T) {
	f := setup(t, 1)
	h := f.mustHold(t, 1, f.seat(0), f.seat(2), f.seat(99)) // A1, A3 and J10
	if _, _, err := f.Confirm(t.Context(), 1, h.ID, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE price_groups SET price_cents = price_cents * 2`); err != nil {
		t.Fatal(err)
	}
	fresh, err := newFixture(t.Context(), f.env) // with nothing cached
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.layout.Seats[0].PriceCents; got != 10000 {
		t.Fatalf("the new price is %d, want 10000", got)
	}
	list, err := fresh.List(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	seats := list[0].Seats
	if seats[0].PriceCents != 5000 || seats[1].PriceCents != 10000 || seats[2].PriceCents != 1000 || seats[1].PriceGroup != "VIP" {
		t.Fatalf("ticket: %+v", seats)
	}
}
