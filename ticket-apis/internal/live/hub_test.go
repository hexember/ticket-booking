package live

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

func newTestHub(t *testing.T, rdb *redis.Client, prefix string) *Hub {
	h := NewHub(rdb, prefix, slog.New(slog.DiscardHandler))
	t.Cleanup(h.Close)
	return h
}

func dial(t *testing.T, h *Hub) *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h.Serve(w, r, 1, 0); err != nil {
			http.Error(w, err.Error(), 503)
		}
	}))
	t.Cleanup(srv.Close)
	c, _, err := websocket.Dial(t.Context(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func viewers(h *Hub) (n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.rooms {
		n += len(r.viewers)
	}
	return n
}

func TestFullQueueKicksOnlyTheSlowViewer(t *testing.T) {
	env := testutil.Setup(t)
	h := newTestHub(t, env.Redis, env.Prefix)
	kicked := map[string]bool{}
	slow := &viewer{queue: make(chan string, 1), kick: func() { kicked["slow"] = true }}
	quick := &viewer{queue: make(chan string, 10), kick: func() { kicked["quick"] = true }}
	for _, v := range []*viewer{slow, quick} {
		if err := h.join(t.Context(), 1, v); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		h.broadcast(h.channel(1), "x")
	}
	if !kicked["slow"] || kicked["quick"] || len(quick.queue) != 3 {
		t.Fatalf("kicked %v, quick viewer has %d messages", kicked, len(quick.queue))
	}
	h.leave(1, slow)
	h.leave(1, quick)
}

// A page that no longer answers pings is dropped after two of them.
func TestSilentViewerIsDropped(t *testing.T) {
	env := testutil.Setup(t)
	h := newTestHub(t, env.Redis, env.Prefix)
	h.PingEvery = 100 * time.Millisecond
	alive := dial(t, h)
	go alive.Read(context.Background()) // reading is what answers pings
	dial(t, h)                          // never reads
	if n := viewers(h); n != 2 {
		t.Fatalf("%d viewers", n)
	}
	time.Sleep(time.Second)
	if n := viewers(h); n != 1 {
		t.Fatalf("%d viewers, want only the one that answers", n)
	}
}

// If the Redis connection breaks, messages may be lost, so every page must
// reconnect and fetch the map again.
func TestBrokenSubscriptionClosesSockets(t *testing.T) {
	env := testutil.Setup(t)
	opt := *env.Redis.Options()
	opt.ClientName = "ticket_booking_test_hub" // so we break only our own connection
	rdb := redis.NewClient(&opt)
	t.Cleanup(func() { rdb.Close() })
	h := newTestHub(t, rdb, env.Prefix)
	c := dial(t, h)

	killed := 0
	for line := range strings.Lines(env.Redis.ClientList(t.Context()).Val()) {
		if strings.Contains(line, "name="+opt.ClientName+" ") && strings.Contains(line, " sub=1 ") {
			id := strings.TrimPrefix(strings.Fields(line)[0], "id=")
			killed += int(env.Redis.ClientKillByFilter(t.Context(), "ID", id).Val())
		}
	}
	if killed != 1 {
		t.Fatalf("killed %d connections, want 1", killed)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("err = %v", err)
	}
	dial(t, h) // and coming back works
}
