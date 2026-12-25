// Package api is the HTTP layer: routes, middleware and JSON.
package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/docs"
)

const readTimeout = time.Second

// Deps is everything the HTTP layer needs. main.go fills it in.
type Deps struct {
	Pool        *pgxpool.Pool
	Redis       *redis.Client
	Catalog     *catalog.Catalog
	Log         *slog.Logger
	Development bool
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
	if d.Development {
		docs.Register(mux)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, codeNotFound, "There is nothing at this address.")
	})
	s.handler = s.logRequests(mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// routes lists every endpoint in openapi.yaml. A test compares the two.
func (s *Server) routes() []route {
	return []route{
		{"GET", "/healthz", s.health},
		{"GET", "/api/v1/events", s.listEvents},
		{"GET", "/api/v1/events/{id}/shows", s.listEventShows},
		{"GET", "/api/v1/shows/{id}/seats", s.getSeats},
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
