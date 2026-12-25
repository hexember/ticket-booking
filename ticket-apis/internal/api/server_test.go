package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/booking"
	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
	"github.com/hexember/ticket-booking/ticket-apis/internal/docs"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
	"github.com/hexember/ticket-booking/ticket-apis/internal/live"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

const testOrigin = "http://localhost:5173"

func testDeps(t *testing.T) Deps {
	env := testutil.Setup(t)
	log := slog.New(slog.DiscardHandler)
	cat := catalog.New(env.Pool)
	holds := hold.New(env.Pool, env.Redis, env.Prefix, log)
	hub := live.NewHub(env.Redis, env.Prefix, log)
	t.Cleanup(hub.Close)
	return Deps{
		Pool:        env.Pool,
		Redis:       env.Redis,
		Catalog:     cat,
		Log:         log,
		RedisPrefix: env.Prefix,
		Auth:        auth.New(env.Pool, env.Redis, env.Prefix, "a-key-only-for-tests-0123456789ab", &testutil.Inbox{}),
		Holds:       holds,
		Bookings:    booking.New(env.Pool, holds, cat, log),
		Live:        hub,
		Limits:      DefaultLimits,
		Development: true,

		AllowedOrigins: []string{testOrigin},
	}
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("not a JSON error: %s", w.Body)
	}
	return body.Error.Code
}

func TestHealth(t *testing.T) {
	d := testDeps(t)
	if w := get(New(d), "/healthz"); w.Code != 200 {
		t.Fatalf("both up: %d %s", w.Code, w.Body)
	}

	// Nothing listens on port 1, which is as good as a stopped server.
	deadPool, err := pgxpool.New(t.Context(), "postgres://localhost:1/ticket_booking_test")
	if err != nil {
		t.Fatal(err)
	}
	defer deadPool.Close()
	noPostgres := d
	noPostgres.Pool = deadPool
	if w := get(New(noPostgres), "/healthz"); w.Code != 503 || errorCode(t, w) != "try_again" {
		t.Errorf("Postgres down: %d %s", w.Code, w.Body)
	}

	deadRedis := redis.NewClient(&redis.Options{Addr: "localhost:1"})
	defer deadRedis.Close()
	noRedis := d
	noRedis.Redis = deadRedis
	if w := get(New(noRedis), "/healthz"); w.Code != 503 || errorCode(t, w) != "try_again" {
		t.Errorf("Redis down: %d %s", w.Code, w.Body)
	}
}

func TestDocsOnlyInDevelopment(t *testing.T) {
	d := testDeps(t)
	paths := []string{"/docs", "/docs/openapi.yaml", "/docs/swagger-ui-bundle.js", "/docs/swagger-ui.css"}
	for _, p := range paths {
		if w := get(New(d), p); w.Code != 200 {
			t.Errorf("development %s: %d", p, w.Code)
		}
	}
	d.Development = false
	for _, p := range paths {
		if w := get(New(d), p); w.Code != 404 {
			t.Errorf("production %s: %d", p, w.Code)
		}
	}
}

func TestPanicBecomesJSONError(t *testing.T) {
	s := New(testDeps(t))
	w := httptest.NewRecorder()
	s.logRequests(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })).
		ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || errorCode(t, w) != "internal_error" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestOpenAPIMatchesRoutes(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(docs.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	var documented, served []string
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented = append(documented, method+" "+path)
		}
	}
	for _, rt := range New(testDeps(t)).routes() {
		served = append(served, rt.method+" "+rt.path)
	}
	slices.Sort(documented)
	slices.Sort(served)
	if !slices.Equal(documented, served) {
		t.Fatalf("openapi.yaml:\n  %s\nserver:\n  %s",
			strings.Join(documented, "\n  "), strings.Join(served, "\n  "))
	}
}
