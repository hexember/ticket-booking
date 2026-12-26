// Package live passes seat changes from Redis to every open seat map, and
// gives seats back early when their holder leaves.
package live

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	queueSize   = 64
	callTimeout = time.Second
	joinTimeout = 2 * time.Second
)

var errClosed = errors.New("the server is shutting down")

// Hub knows every open socket on this Go server, by show. It listens to a
// show's Redis channel only while someone here is watching that show.
type Hub struct {
	PingEvery   time.Duration
	LeaveGrace  time.Duration // seats are freed this long after a user is gone
	HiddenGrace time.Duration // the same, if they had only switched apps

	rdb    *redis.Client
	prefix string
	log    *slog.Logger
	pubsub *redis.PubSub

	mu     sync.Mutex
	rooms  map[string]*room // by Redis channel
	closed bool
	open   sync.WaitGroup // one per viewer
}

// room is the viewers of one show on this Go server.
type room struct {
	viewers    map[*viewer]struct{}
	subscribed chan struct{} // closed once Redis confirms
	isReady    bool
}

type viewer struct {
	queue chan string
	kick  context.CancelFunc // closes the socket
}

func NewHub(rdb *redis.Client, prefix string, log *slog.Logger) *Hub {
	h := &Hub{
		PingEvery: 25 * time.Second, LeaveGrace: time.Minute, HiddenGrace: 3 * time.Minute,
		rdb: rdb, prefix: prefix, log: log,
		pubsub: rdb.Subscribe(context.Background()), rooms: map[string]*room{},
	}
	go h.listen(h.pubsub.ChannelWithSubscriptions())
	return h
}

// Close closes every socket and waits until each has been cleaned up.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for _, r := range h.rooms {
		r.kickAll()
	}
	h.mu.Unlock()
	h.open.Wait()
	h.pubsub.Close()
}

func (r *room) kickAll() {
	for v := range r.viewers {
		v.kick()
	}
}

func (h *Hub) channel(showID int64) string {
	return h.prefix + "show:" + strconv.FormatInt(showID, 10)
}

func (h *Hub) listen(events <-chan any) {
	for e := range events {
		switch e := e.(type) {
		case *redis.Message:
			h.broadcast(e.Channel, e.Payload)
		case *redis.Subscription:
			if e.Kind == "subscribe" {
				h.onSubscribed(e.Channel)
			}
		}
	}
}

func (h *Hub) broadcast(channel, payload string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[channel]
	if r == nil {
		return
	}
	for v := range r.viewers {
		select {
		case v.queue <- payload:
		default:
			v.kick() // too slow; the page reconnects and fetches a fresh map
		}
	}
}

func (h *Hub) onSubscribed(channel string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[channel]
	if r == nil {
		return
	}
	if !r.isReady {
		r.isReady = true
		close(r.subscribed)
		return
	}
	// A second confirmation means the Redis connection broke and came back.
	// Messages may be lost, so make every page here start again.
	h.log.Warn("redis subscription was interrupted", "channel", channel, "viewers", len(r.viewers))
	r.kickAll()
}

// join adds a viewer and returns once this server really receives the show's
// messages. Only then may the page fetch the map, or it could miss a change.
func (h *Hub) join(ctx context.Context, showID int64, v *viewer) error {
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	channel := h.channel(showID)

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errClosed
	}
	h.open.Add(1)
	r := h.rooms[channel]
	if r == nil {
		r = &room{viewers: map[*viewer]struct{}{}, subscribed: make(chan struct{})}
		h.rooms[channel] = r
		if err := h.pubsub.Subscribe(ctx, channel); err != nil {
			// The library tries again by itself. Wait for that below.
			h.log.Error("subscribe failed", "channel", channel, "err", err)
		}
	}
	r.viewers[v] = struct{}{}
	h.mu.Unlock()

	select {
	case <-r.subscribed:
		return nil
	case <-ctx.Done():
		h.leave(showID, v)
		return ctx.Err()
	}
}

func (h *Hub) leave(showID int64, v *viewer) {
	defer h.open.Done()
	channel := h.channel(showID)
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[channel]
	delete(r.viewers, v)
	if len(r.viewers) > 0 {
		return
	}
	delete(h.rooms, channel)
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := h.pubsub.Unsubscribe(ctx, channel); err != nil {
		h.log.Error("unsubscribe failed", "channel", channel, "err", err)
	}
}
