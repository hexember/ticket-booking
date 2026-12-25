package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

func seatIDs(t *testing.T, s *Server, show string) []string {
	t.Helper()
	var ids []string
	for _, seat := range decode[seatMap](t, get(s, "/api/v1/shows/"+show+"/seats"), 200).Seats {
		ids = append(ids, strconv.FormatInt(seat.ID, 10))
	}
	return ids
}

func holdBody(ids ...string) string {
	b, _ := json.Marshal(map[string][]string{"seat_ids": ids})
	return string(b)
}

func TestHoldEndpoints(t *testing.T) {
	s, inbox := withInbox(t, nil)
	alice := login(t, s, inbox, "+9779800000001")
	bob := login(t, s, inbox, "+9779800000002")
	show := firstShow(t, s, "film")
	seats := seatIDs(t, s, show)
	path := "/api/v1/shows/" + show + "/hold"

	if w := call(s, "PUT", path, holdBody(seats[0]), nil); w.Code != 401 {
		t.Errorf("logged out: %d", w.Code)
	}
	if w := call(s, "GET", path, "", alice); w.Code != 404 {
		t.Errorf("no hold yet: %d", w.Code)
	}
	h := decode[hold.Hold](t, call(s, "PUT", path, holdBody(seats[0], seats[1]), alice), 200)
	if got := decode[hold.Hold](t, call(s, "GET", path, "", alice), 200); got.ID != h.ID {
		t.Errorf("GET %+v, PUT %+v", got, h)
	}

	w := call(s, "PUT", path, holdBody(seats[1], seats[2]), bob)
	var e errorBody
	json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 409 || e.Error.Code != "seats_taken" || len(e.Error.SeatIDs) != 1 || e.Error.SeatIDs[0] != seats[1] {
		t.Errorf("taken: %d %s", w.Code, w.Body)
	}

	m := decode[seatMap](t, get(s, "/api/v1/shows/"+show+"/seats"), 200)
	if m.Seats[0].Status != "held" || m.Seats[1].Status != "held" || m.Seats[2].Status != "free" || m.Seq != 1 {
		t.Errorf("map: %+v seq %d", m.Seats[:3], m.Seq)
	}
	if w := call(s, "DELETE", path, "", alice); w.Code != 204 {
		t.Errorf("delete: %d", w.Code)
	}
	decode[hold.Hold](t, call(s, "PUT", path, holdBody(seats[1], seats[2]), bob), 200)
}

func TestHoldRefusesBadSeatLists(t *testing.T) {
	s, inbox := withInbox(t, nil)
	alice := login(t, s, inbox, testPhone)
	film, sport := firstShow(t, s, "film"), firstShow(t, s, "sport")
	seats := seatIDs(t, s, film)
	for name, body := range map[string]string{
		"no seats":             holdBody(),
		"seven seats":          holdBody(seats[:7]...),
		"a repeated seat":      holdBody(seats[0], seats[0]),
		"another show's seat":  holdBody(seatIDs(t, s, sport)[0]),
		"an odd way to say it": holdBody("0" + seats[0]),
		"not JSON":             "seats please",
		"a huge body":          holdBody(strings.Repeat("1", maxBody)),
	} {
		if w := call(s, "PUT", "/api/v1/shows/"+film+"/hold", body, alice); w.Code != 400 || errorCode(t, w) != "invalid_request" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestHoldRefusesAStartedShow(t *testing.T) {
	s, inbox := withInbox(t, nil)
	alice := login(t, s, inbox, testPhone)
	show := firstShow(t, s, "film")
	if _, err := s.Pool.Exec(t.Context(), `UPDATE shows SET starts_at = now() - interval '3 days' WHERE id = $1`, show); err != nil {
		t.Fatal(err)
	}
	seats := seatIDs(t, s, show) // an old show still has a seat map
	if w := call(s, "PUT", "/api/v1/shows/"+show+"/hold", holdBody(seats[0]), alice); w.Code != 400 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestHoldLimit(t *testing.T) {
	s, inbox := withInbox(t, nil)
	alice := login(t, s, inbox, testPhone)
	path := "/api/v1/shows/" + firstShow(t, s, "film") + "/hold"
	for i := range 21 { // release and hold share one limit
		want := 204
		if i == 20 {
			want = 429
		}
		if w := call(s, "DELETE", path, "", alice); w.Code != want {
			t.Fatalf("request %d: %d, want %d", i+1, w.Code, want)
		}
	}
}
