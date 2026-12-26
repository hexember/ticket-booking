package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
)

type eventsAnswer struct{ Events []catalog.Event }
type showsAnswer struct{ Venues []venueShows }

func decode[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var v T
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	return v
}

// firstShow returns the first show of the first event in a category.
func firstShow(t *testing.T, s *Server, category string) string {
	t.Helper()
	events := decode[eventsAnswer](t, get(s, "/api/v1/events?category="+category), 200).Events
	shows := decode[showsAnswer](t, get(s, "/api/v1/events/"+strconv.FormatInt(events[0].ID, 10)+"/shows"), 200)
	return strconv.FormatInt(shows.Venues[0].Shows[0].ID, 10)
}

func TestEvents(t *testing.T) {
	s := New(testDeps(t))
	for category, want := range map[string]int{"": 4, "film": 2, "concert": 1, "sport": 1, "opera": 0} {
		got := decode[eventsAnswer](t, get(s, "/api/v1/events?category="+category), 200).Events
		if got == nil || len(got) != want {
			t.Errorf("category %q: %d events, want %d", category, len(got), want)
		}
	}
}

func TestEventShows(t *testing.T) {
	s := New(testDeps(t))
	film := decode[eventsAnswer](t, get(s, "/api/v1/events?category=film"), 200).Events[0]
	base := "/api/v1/events/" + strconv.FormatInt(film.ID, 10) + "/shows"
	count := func(query string) (n int) {
		for _, v := range decode[showsAnswer](t, get(s, base+query), 200).Venues {
			n += len(v.Shows)
		}
		return n
	}
	loc, _ := time.LoadLocation("Asia/Kathmandu")
	tomorrow := time.Now().In(loc).AddDate(0, 0, 1).Format(time.DateOnly)
	for query, want := range map[string]int{
		"":                                 14, // 2 a day for 7 days
		"?date=" + tomorrow:                2,
		"?city=Kathmandu&date=" + tomorrow: 2,
		"?city=Lalitpur":                   0,
		"?date=2001-01-01":                 0,
	} {
		if n := count(query); n != want {
			t.Errorf("%q: %d shows, want %d", query, n, want)
		}
	}
	for path, want := range map[string]int{
		base + "?date=tomorrow":     400,
		"/api/v1/events/abc/shows":  400,
		"/api/v1/events/9999/shows": 404,
	} {
		if w := get(s, path); w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}

// The date filter uses the venue's own day, not the UTC day.
func TestShowDateIsLocalToVenue(t *testing.T) {
	d := testDeps(t)
	var event int64
	err := d.Pool.QueryRow(t.Context(), `
		WITH e AS (INSERT INTO events (category, title) VALUES ('play', 'Midnight') RETURNING id),
		     v AS (INSERT INTO venues (name, city, timezone) VALUES ('Hall', 'Kathmandu', 'Asia/Kathmandu') RETURNING id),
		     l AS (INSERT INTO layouts (venue_id, name) SELECT id, 'Main' FROM v RETURNING id)
		INSERT INTO shows (event_id, layout_id, starts_at)
		SELECT e.id, l.id, '2099-03-01 00:30 Asia/Kathmandu' FROM e, l RETURNING event_id`).Scan(&event)
	if err != nil {
		t.Fatal(err)
	}
	s := New(d)
	base := "/api/v1/events/" + strconv.FormatInt(event, 10) + "/shows?date="
	if v := decode[showsAnswer](t, get(s, base+"2099-03-01"), 200).Venues; len(v) != 1 {
		t.Error("not found on its local day")
	}
	if v := decode[showsAnswer](t, get(s, base+"2099-02-28"), 200).Venues; len(v) != 0 {
		t.Error("found on its UTC day")
	}
}

func TestSeatMap(t *testing.T) {
	s := New(testDeps(t))
	for category, want := range map[string]struct{ seats, sections, perRow, side, vip, front int }{
		"film":  {100, 1, 10, 2, 12, 18},
		"sport": {400, 4, 20, 4, 96, 144},
	} {
		m := decode[seatMap](t, get(s, "/api/v1/shows/"+firstShow(t, s, category)+"/seats"), 200)
		sections := map[string]int{}
		prices := map[string]int{}
		for _, seat := range m.Seats {
			sections[seat.Section]++
			group := fmt.Sprint(seat.PriceGroup, " ", seat.PriceCents)
			prices[group]++
			// The middle 60% of the first two rows, then the rest of the first three.
			wantGroup := "General 1000"
			if row := seat.Row; (row == "A" || row == "B") && seat.Number > want.side && seat.Number <= want.perRow-want.side {
				wantGroup = "VIP 10000"
			} else if row <= "C" {
				wantGroup = "Front row 5000"
			}
			if group != wantGroup {
				t.Errorf("%s: row %s seat %d is %s, want %s", category, seat.Row, seat.Number, group, wantGroup)
			}
			if seat.Status != "free" {
				t.Errorf("seat %d is %s", seat.ID, seat.Status)
			}
		}
		if len(m.Seats) != want.seats || len(sections) != want.sections {
			t.Errorf("%s: %d seats in %d sections, want %d in %d", category, len(m.Seats), len(sections), want.seats, want.sections)
		}
		if prices["VIP 10000"] != want.vip || prices["Front row 5000"] != want.front {
			t.Errorf("%s: seats by price: %v", category, prices)
		}
		for name, n := range sections {
			if n != 100 {
				t.Errorf("section %q has %d seats", name, n)
			}
		}
	}
	if w := get(s, "/api/v1/shows/9999/seats"); w.Code != 404 {
		t.Errorf("unknown show: %d", w.Code)
	}
}

func TestSeedTwiceChangesNothing(t *testing.T) {
	d := testDeps(t)
	count := func() (n [4]int) {
		err := d.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM events), (SELECT count(*) FROM layouts),
			(SELECT count(*) FROM seats), (SELECT count(*) FROM shows)`).Scan(&n[0], &n[1], &n[2], &n[3])
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	if err := catalog.Seed(t.Context(), d.Pool, time.Now()); err != nil {
		t.Fatal(err)
	}
	if after := count(); before != after || before != [4]int{4, 3, 600, 35} {
		t.Fatalf("before %v, after %v", before, after)
	}
}
