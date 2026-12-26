package hold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

type fixture struct {
	*Service
	env    testutil.Env
	show   catalog.Show
	layout *catalog.Layout
}

func setup(t *testing.T) fixture {
	t.Helper()
	env := testutil.Setup(t)
	cat := catalog.New(env.Pool)
	show, err := cat.Show(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := cat.Layout(t.Context(), show.LayoutID)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{New(env.Pool, env.Redis, env.Prefix, slog.New(slog.DiscardHandler)), env, show, layout}
}

func (f fixture) seats(n ...int) (ids []string) {
	for _, i := range n {
		ids = append(ids, fmt.Sprint(f.layout.Seats[i].ID))
	}
	return ids
}

func (f fixture) status(t *testing.T) SeatStatus {
	t.Helper()
	st, err := f.SeatStatus(t.Context(), f.show, f.layout)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (f fixture) mustHold(t *testing.T, user int64, seats []string) Hold {
	t.Helper()
	h, err := f.Hold(t.Context(), f.show, user, seats)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Phase 4 "done when": 2,000 people, two seats, one winner.
func Test2000PeopleOneWinner(t *testing.T) {
	f := setup(t)
	seats := f.seats(12, 13)
	var won, taken atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for user := range int64(2000) {
		wg.Go(func() {
			<-start
			_, err := f.Hold(t.Context(), f.show, user+1, seats)
			var te *TakenError
			switch {
			case err == nil:
				won.Add(1)
			case errors.As(err, &te):
				taken.Add(1)
			default:
				t.Errorf("user %d: %v", user+1, err)
			}
		})
	}
	close(start)
	wg.Wait()
	t.Logf("won: %d, told the seats are taken: %d", won.Load(), taken.Load())
	if won.Load() != 1 || taken.Load() != 1999 {
		t.Fatal("want exactly 1 winner and 1999 losers")
	}
	if st := f.status(t); len(st.Held) != 2 || !st.Held[seats[0]] || !st.Held[seats[1]] {
		t.Fatalf("held = %v", st.Held)
	}
}

// Phase 4 "done when": an expired hold frees its seats within two seconds.
func TestExpiredHoldIsFreedAndAnnounced(t *testing.T) {
	f := setup(t)
	f.TTL = 500 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.Sweep(ctx, func(context.Context, string) (bool, error) { return false, nil })

	sub := f.env.Redis.Subscribe(t.Context(), f.prefix+"show:1")
	defer sub.Close()
	if _, err := sub.Receive(t.Context()); err != nil {
		t.Fatal(err)
	}
	seats := f.seats(12, 13)
	h := f.mustHold(t, 1, seats)

	var msg struct {
		Seq            int64
		Held, Released []string
	}
	for msg.Released == nil {
		select {
		case m := <-sub.Channel():
			if err := json.Unmarshal([]byte(m.Payload), &msg); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the seats were never announced as free")
		}
	}
	late := time.Since(h.ExpiresAt)
	t.Logf("announced %v after the hold ended", late.Round(time.Millisecond))
	if late > 2*time.Second || !slices.Equal(msg.Released, seats) || msg.Seq != 2 {
		t.Fatalf("late by %v, message %+v", late, msg)
	}
	if st := f.status(t); len(st.Held) != 0 || st.Seq != 2 {
		t.Fatalf("status = %+v", st)
	}
	f.mustHold(t, 2, seats)
}

func TestSwappingSeatsKeepsTheHoldAndItsEnd(t *testing.T) {
	f := setup(t)
	first := f.mustHold(t, 1, f.seats(1, 2))
	time.Sleep(20 * time.Millisecond)
	second := f.mustHold(t, 1, f.seats(2, 3))
	if second.ID != first.ID || !second.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("first %+v, second %+v", first, second)
	}
	if left := first.ExpiresAt.Sub(first.ServerTime); left > defaultTTL || left < defaultTTL-time.Second {
		t.Fatalf("a new hold lasts %v", left)
	}
	if st := f.status(t); len(st.Held) != 2 || st.Held[f.seats(1)[0]] {
		t.Fatalf("held = %v", st.Held)
	}
	got, err := f.Current(t.Context(), 1, 1)
	if err != nil || got.ID != first.ID || !slices.Equal(got.SeatIDs, f.seats(2, 3)) || !got.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("current = %+v, %v", got, err)
	}
}

func TestAllSeatsOrNone(t *testing.T) {
	f := setup(t)
	f.mustHold(t, 1, f.seats(5))
	_, err := f.Hold(t.Context(), f.show, 2, f.seats(4, 5, 6))
	var taken *TakenError
	if !errors.As(err, &taken) || !slices.Equal(taken.SeatIDs, f.seats(5)) {
		t.Fatalf("err = %v", err)
	}
	if st := f.status(t); len(st.Held) != 1 {
		t.Fatalf("held = %v", st.Held)
	}
}

func TestRelease(t *testing.T) {
	f := setup(t)
	f.mustHold(t, 1, f.seats(1, 2))
	for range 2 { // the second time there is nothing to release
		if err := f.Release(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Current(t.Context(), 1, 1); !errors.Is(err, ErrNoHold) {
		t.Fatal(err)
	}
	if st := f.status(t); len(st.Held) != 0 {
		t.Fatalf("held = %v", st.Held)
	}
}

func TestNoChangesWhileConfirming(t *testing.T) {
	f := setup(t)
	h := f.mustHold(t, 1, f.seats(1))
	f.env.Redis.HSet(t.Context(), f.prefix+"hold:"+h.ID, "confirming", 1)
	if _, err := f.Hold(t.Context(), f.show, 1, f.seats(2)); !errors.Is(err, ErrConfirming) {
		t.Errorf("hold: %v", err)
	}
	if err := f.Release(t.Context(), 1, 1); !errors.Is(err, ErrConfirming) {
		t.Errorf("release: %v", err)
	}
}

// The booked list comes back from Postgres when Redis has lost it.
func TestBookedSeatsComeFromPostgres(t *testing.T) {
	f := setup(t)
	seat := f.seats(7)
	_, err := f.env.Pool.Exec(t.Context(), `
		WITH u AS (INSERT INTO users (phone) VALUES ('+9779800000000') RETURNING id),
		     b AS (INSERT INTO bookings (user_id, show_id, hold_id, idempotency_key)
		           SELECT id, 1, gen_random_uuid(), gen_random_uuid() FROM u RETURNING id)
		INSERT INTO booking_seats SELECT b.id, 1, $1, $2, 1000 FROM b`, f.show.LayoutID, f.layout.Seats[7].ID)
	if err != nil {
		t.Fatal(err)
	}
	var taken *TakenError
	if _, err := f.Hold(t.Context(), f.show, 1, seat); !errors.As(err, &taken) {
		t.Fatalf("err = %v", err)
	}
	if st := f.status(t); len(st.Booked) != 2 || !st.Booked[seat[0]] { // the seat and noSeat
		t.Fatalf("booked = %v", st.Booked)
	}
	for _, key := range []string{"booked:1", "booked_ready:1"} {
		at := time.UnixMilli(f.env.Redis.PExpireTime(t.Context(), f.prefix+key).Val().Milliseconds())
		if !at.Equal(f.show.StartsAt.Add(24 * time.Hour)) {
			t.Errorf("%s ends at %v", key, at)
		}
	}
}
