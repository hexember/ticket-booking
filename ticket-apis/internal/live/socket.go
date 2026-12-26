package live

import (
	"context"
	_ "embed"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	writeTimeout = 10 * time.Second
	maxMissed    = 2
	// presence.lua forgets connections after an hour, so say hello again
	// well before that.
	rejoinEvery = 20 * time.Minute
)

var (
	//go:embed presence.lua
	presenceLua string
	presence    = redis.NewScript(presenceLua)
)

// Serve runs one WebSocket until it ends. userID is 0 for a guest. The caller
// has already checked the Origin. An error means nothing was answered yet.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, showID, userID int64) error {
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	v := &viewer{queue: make(chan string, queueSize), kick: cancel}
	if err := h.join(r.Context(), showID, v); err != nil {
		return err
	}
	defer h.leave(showID, v)

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // our own Origin check ran
	if err != nil {
		h.log.Info("websocket refused", "err", err) // Accept has answered
		return nil
	}
	defer conn.CloseNow()
	conn.SetReadLimit(256)

	grace := new(atomic.Int64)
	grace.Store(int64(h.LeaveGrace))
	connID := uuid.NewString()
	if userID != 0 {
		h.presence(showID, userID, connID, "join", 0)
		defer func() { h.presence(showID, userID, connID, "leave", time.Duration(grace.Load())) }()
	}

	go func() {
		defer cancel()
		h.read(conn, grace)
	}()
	go func() {
		defer cancel()
		h.ping(ctx, conn, func() {
			if userID != 0 {
				h.presence(showID, userID, connID, "join", 0)
			}
		})
	}()

	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusGoingAway, "please reconnect")
			return nil
		case msg := <-v.queue:
			writeCtx, done := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(writeCtx, websocket.MessageText, []byte(msg))
			done()
			if err != nil {
				return nil
			}
		}
	}
}

// read listens for the page's two messages. Closing a tab sends "hidden" and
// then "leaving", so the last one counts. It ends when the socket closes: a
// cancelled read would cut the socket before the page hears why.
func (h *Hub) read(conn *websocket.Conn, grace *atomic.Int64) {
	for {
		_, msg, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		switch string(msg) {
		case "hidden":
			grace.Store(int64(h.HiddenGrace))
		case "leaving":
			grace.Store(int64(h.LeaveGrace))
			return
		}
	}
}

// ping ends when two replies in a row are missing.
func (h *Hub) ping(ctx context.Context, conn *websocket.Conn, rejoin func()) {
	tick := time.NewTicker(h.PingEvery)
	defer tick.Stop()
	missed, joined := 0, time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		pingCtx, done := context.WithTimeout(ctx, h.PingEvery)
		err := conn.Ping(pingCtx)
		done()
		if err == nil {
			missed = 0
			if time.Since(joined) > rejoinEvery {
				rejoin()
				joined = time.Now()
			}
			continue
		}
		if missed++; missed == maxMissed {
			conn.CloseNow() // nobody is there to say goodbye to
			return
		}
	}
}

// presence tells Redis that a user's tab opened or closed. When the last tab
// is gone the hold is shortened, and coming back in time restores it.
func (h *Hub) presence(showID, userID int64, connID, event string, grace time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	err := presence.Run(ctx, h.rdb, []string{h.prefix}, showID, userID, connID, event, grace.Milliseconds()).Err()
	if err != nil {
		h.log.Error("presence failed", "event", event, "err", err)
	}
}
