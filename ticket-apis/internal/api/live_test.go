package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
	"github.com/hexember/ticket-booking/ticket-apis/internal/live"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

type liveMessage struct {
	Seq                    int64
	Held, Released, Booked []string
}

// liveFixture is two Go servers that share only Postgres and Redis.
type liveFixture struct {
	s1, s2     *Server
	url1, url2 string
	alice      *http.Cookie
	show       string
	seats      []string
}

const testGrace = time.Second // instead of 60

func setupLive(t *testing.T) liveFixture {
	t.Helper()
	var d2 Deps
	var inbox *testutil.Inbox
	var f liveFixture
	f.s1, inbox = withInbox(t, func(d *Deps) {
		d.Limits.Hold.Count = 1000
		d.Live.LeaveGrace, d.Live.HiddenGrace = testGrace, 4*testGrace
		d2 = *d
	})
	d2.Live = live.NewHub(d2.Redis, d2.RedisPrefix, slog.New(slog.DiscardHandler))
	d2.Live.LeaveGrace, d2.Live.HiddenGrace = testGrace, 4*testGrace
	t.Cleanup(d2.Live.Close)
	f.s2 = New(d2)

	h1, h2 := httptest.NewServer(f.s1), httptest.NewServer(f.s2)
	t.Cleanup(h1.Close)
	t.Cleanup(h2.Close)
	f.url1, f.url2 = h1.URL, h2.URL

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go d2.Holds.Sweep(ctx, d2.Bookings.Exists)

	f.alice = login(t, f.s1, inbox, testPhone)
	f.show = firstShow(t, f.s1, "film")
	f.seats = seatIDs(t, f.s1, f.show)
	return f
}

func (f liveFixture) dial(t *testing.T, url string, cookie *http.Cookie) *websocket.Conn {
	t.Helper()
	header := http.Header{"Origin": {testOrigin}}
	if cookie != nil {
		header.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	c, _, err := websocket.Dial(t.Context(), url+"/api/v1/shows/"+f.show+"/live", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func (f liveFixture) hold(t *testing.T, seats ...string) hold.Hold {
	t.Helper()
	return decode[hold.Hold](t, call(f.s1, "PUT", "/api/v1/shows/"+f.show+"/hold", holdBody(seats...), f.alice), 200)
}

func (f liveFixture) seatStatus(t *testing.T, i int) string {
	t.Helper()
	return decode[seatMap](t, get(f.s2, "/api/v1/shows/"+f.show+"/seats"), 200).Seats[i].Status
}

func read(t *testing.T, c *websocket.Conn) (liveMessage, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, raw, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m liveMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m, string(raw)
}

// Phase 6 "done when": a hold made through one server appears on the other.
func TestHoldAppearsOnTheOtherServer(t *testing.T) {
	f := setupLive(t)
	guest := f.dial(t, f.url2, nil)
	h := f.hold(t, f.seats[12], f.seats[13])
	m, raw := read(t, guest)
	if m.Seq != 1 || len(m.Held) != 2 || m.Held[0] != f.seats[12] {
		t.Fatalf("message = %s", raw)
	}
	if strings.Contains(raw, h.ID) || strings.Contains(raw, "user") {
		t.Fatalf("the message says who holds the seats: %s", raw)
	}
	if w := call(f.s1, "DELETE", "/api/v1/shows/"+f.show+"/hold", "", f.alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if m, raw := read(t, guest); m.Seq != 2 || len(m.Released) != 2 {
		t.Fatalf("message = %s", raw)
	}
}

// Phase 6 "done when": closing one of two tabs frees nothing, closing the
// last one frees the seats after the grace time.
func TestClosingTabs(t *testing.T) {
	f := setupLive(t)
	tab1, tab2 := f.dial(t, f.url1, f.alice), f.dial(t, f.url2, f.alice) // on different servers
	f.hold(t, f.seats[0])

	tab1.Write(t.Context(), websocket.MessageText, []byte("leaving"))
	tab1.CloseNow()
	time.Sleep(2 * testGrace)
	if st := f.seatStatus(t, 0); st != "held" {
		t.Fatalf("one tab is still open, but the seat is %s", st)
	}

	tab2.Write(t.Context(), websocket.MessageText, []byte("hidden")) // closing a tab sends both
	tab2.Write(t.Context(), websocket.MessageText, []byte("leaving"))
	tab2.CloseNow()
	time.Sleep(testGrace / 2)
	if st := f.seatStatus(t, 0); st != "held" {
		t.Fatalf("too early: the seat is %s", st)
	}
	time.Sleep(testGrace)
	if st := f.seatStatus(t, 0); st != "free" {
		t.Fatalf("too late: the seat is %s", st)
	}
}

func TestSwitchingAppsWaitsLonger(t *testing.T) {
	f := setupLive(t)
	tab := f.dial(t, f.url1, f.alice)
	f.hold(t, f.seats[0])
	tab.Write(t.Context(), websocket.MessageText, []byte("hidden"))
	time.Sleep(100 * time.Millisecond)
	tab.CloseNow()
	time.Sleep(2 * testGrace)
	if st := f.seatStatus(t, 0); st != "held" {
		t.Fatalf("after 2 grace times: %s", st)
	}
	time.Sleep(3 * testGrace)
	if st := f.seatStatus(t, 0); st != "free" {
		t.Fatalf("after 5 grace times: %s", st)
	}
}

func TestComingBackRestoresTheTimer(t *testing.T) {
	f := setupLive(t)
	tab := f.dial(t, f.url1, f.alice)
	h := f.hold(t, f.seats[0])
	key := f.s1.RedisPrefix + "seat:" + f.show + ":" + f.seats[0]
	tab.CloseNow() // the network dropped: no message
	time.Sleep(testGrace / 2)
	if left := f.s1.Redis.PTTL(t.Context(), key).Val(); left > testGrace {
		t.Fatalf("not shortened: %v left", left)
	}
	f.dial(t, f.url2, f.alice)
	time.Sleep(100 * time.Millisecond)
	if at := f.s1.Redis.PExpireTime(t.Context(), key).Val(); at.Milliseconds() != h.ExpiresAt.UnixMilli() {
		t.Fatalf("ends at %d, want %d", at.Milliseconds(), h.ExpiresAt.UnixMilli())
	}
	time.Sleep(testGrace)
	if st := f.seatStatus(t, 0); st != "held" {
		t.Fatalf("the seat is %s", st)
	}
}

func TestSubscribesOnlyWhileWatched(t *testing.T) {
	f := setupLive(t)
	channel := f.s1.RedisPrefix + "show:" + f.show
	want := func(n int64, when string) {
		t.Helper()
		for range 50 {
			if f.s1.Redis.PubSubNumSub(t.Context(), channel).Val()[channel] == n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: want %d subscribers", when, n)
	}
	want(0, "nobody")
	a, b := f.dial(t, f.url1, nil), f.dial(t, f.url1, nil)
	want(1, "two viewers on one server")
	a.CloseNow()
	time.Sleep(50 * time.Millisecond)
	want(1, "one viewer left")
	b.CloseNow()
	want(0, "all gone")
}

func TestLiveRefusals(t *testing.T) {
	f := setupLive(t)
	for name, tc := range map[string]struct {
		origin, show string
		want         int
	}{
		"other site":   {"https://evil.example", f.show, 403},
		"unknown show": {testOrigin, "9999", 404},
	} {
		_, res, err := websocket.Dial(t.Context(), f.url1+"/api/v1/shows/"+tc.show+"/live",
			&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {tc.origin}}})
		if err == nil || res == nil || res.StatusCode != tc.want {
			t.Errorf("%s: %v %v", name, res, err)
		}
	}
}
