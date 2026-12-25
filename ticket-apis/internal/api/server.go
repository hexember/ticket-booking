// Package api is the HTTP layer: routes, middleware and JSON.
package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/booking"
	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/docs"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
	"github.com/hexember/ticket-booking/ticket-apis/internal/live"
)

const readTimeout = time.Second

// Deps is everything the HTTP layer needs. main.go fills it in.
type Deps struct {
	Pool        *pgxpool.Pool
	Redis       *redis.Client
	Catalog     *catalog.Catalog
	Log         *slog.Logger
	RedisPrefix string
	Auth        *auth.Service
	Holds       *hold.Service
	Bookings    *booking.Service
	Live        *live.Hub
	Limits      Limits
	Development bool
	// AllowedOrigins are the sites whose pages may change things here.
	AllowedOrigins []string
	// TrustedProxies are our own load balancers, if there are any.
	TrustedProxies []netip.Prefix
}

type Server struct {
	Deps
	log     *slog.Logger
	handler http.Handler
}

type route struct {
	method, path string
	handler      http.HandlerFunc
}

func New(d Deps) *Server {
	s := &Server{Deps: d, log: d.Log}
	mux := http.NewServeMux()
	for _, rt := range s.routes() {
		mux.Handle(rt.method+" "+rt.path, rt.handler)
	}
	// Not in routes, because Swagger cannot try a WebSocket.
	mux.Handle("GET /api/v1/shows/{id}/live", s.browsing(s.live))
	if d.Development {
		docs.Register(mux)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, codeNotFound, "There is nothing at this address.")
	})
	s.handler = s.logRequests(s.checkOrigin(mux))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// routes lists every endpoint in openapi.yaml. A test compares the two.
func (s *Server) routes() []route {
	return []route{
		{"GET", "/healthz", s.health},
		{"GET", "/api/v1/events", s.browsing(s.listEvents)},
		{"GET", "/api/v1/events/{id}/shows", s.browsing(s.listEventShows)},
		{"GET", "/api/v1/shows/{id}/seats", s.browsing(s.getSeats)},

		{"POST", "/api/v1/auth/otp/send", s.sendCode},
		{"POST", "/api/v1/auth/otp/verify", s.verifyCode},
		{"GET", "/api/v1/auth/me", s.loggedIn("browse", s.Limits.Browse, s.me)},
		{"POST", "/api/v1/auth/logout", s.loggedIn("browse", s.Limits.Browse, s.logout)},

		{"PUT", "/api/v1/shows/{id}/hold", s.loggedIn("hold", s.Limits.Hold, s.putHold)},
		{"GET", "/api/v1/shows/{id}/hold", s.loggedIn("browse", s.Limits.Browse, s.getHold)},
		{"DELETE", "/api/v1/shows/{id}/hold", s.loggedIn("hold", s.Limits.Hold, s.deleteHold)},

		{"POST", "/api/v1/bookings", s.loggedIn("confirm", s.Limits.Confirm, s.postBooking)},
		{"GET", "/api/v1/bookings", s.loggedIn("browse", s.Limits.Browse, s.listBookings)},
	}
}

// health answers 200 only when both databases answer.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		s.unavailable(w, r, fmt.Errorf("postgres: %w", err))
		return
	}
	if err := s.Redis.Ping(ctx).Err(); err != nil {
		s.unavailable(w, r, fmt.Errorf("redis: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
