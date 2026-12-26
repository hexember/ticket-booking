package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hexember/ticket-booking/ticket-apis/internal/booking"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

func confirm(s *Server, key, holdID string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/v1/bookings", strings.NewReader(`{"hold_id":"`+holdID+`"}`))
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Idempotency-Key", key)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestBookingEndpoints(t *testing.T) {
	const key1, key2 = "0b8f6a52-3c55-4c0e-8a41-2f4f8a1f9d10", "1b8f6a52-3c55-4c0e-8a41-2f4f8a1f9d10"
	s, inbox := withInbox(t, nil)
	alice := login(t, s, inbox, testPhone)
	show := firstShow(t, s, "film")
	seats := seatIDs(t, s, show)
	path := "/api/v1/shows/" + show + "/hold"
	h := decode[hold.Hold](t, call(s, "PUT", path, holdBody(seats[0], seats[1]), alice), 200)

	first := decode[booking.Booking](t, confirm(s, key1, h.ID, alice), 201)
	if again := decode[booking.Booking](t, confirm(s, key1, h.ID, alice), 200); again.ID != first.ID || len(again.Seats) != 2 {
		t.Errorf("first %+v, again %+v", first, again)
	}
	if m := decode[seatMap](t, get(s, "/api/v1/shows/"+show+"/seats"), 200); m.Seats[0].Status != "booked" || m.Seats[2].Status != "free" {
		t.Errorf("map: %+v", m.Seats[:3])
	}
	list := decode[struct{ Bookings []booking.Booking }](t, call(s, "GET", "/api/v1/bookings", "", alice), 200).Bookings
	if len(list) != 1 || list[0].ID != first.ID {
		t.Errorf("list: %+v", list)
	}

	h2 := decode[hold.Hold](t, call(s, "PUT", path, holdBody(seats[2]), alice), 200)
	for name, tc := range map[string]struct {
		key, hold string
		status    int
		code      string
	}{
		"key reused":   {key1, h2.ID, 422, "key_reused"},
		"unknown hold": {key2, "6f1c2f0e-8a5b-4b1e-9f57-0d5f3c1c7a11", 410, "hold_expired"},
		"no key":       {"", h2.ID, 400, "invalid_request"},
		"bad hold":     {key2, "12", 400, "invalid_request"},
	} {
		if w := confirm(s, tc.key, tc.hold, alice); w.Code != tc.status || errorCode(t, w) != tc.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := call(s, "GET", "/api/v1/bookings", "", nil); w.Code != 401 {
		t.Errorf("logged out: %d", w.Code)
	}
}
