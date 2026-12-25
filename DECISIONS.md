# Decisions made while building

Choices the plan left open, in the order they came up. Each takes the simplest option.

## Phase 1

- **One program with subcommands.** `server`, `server migrate up|down` and later commands live in `cmd/server`, because section 4 lists only that folder under `cmd/`. The `make` commands call them.
- **Migrations are compiled in.** `migrations/migrations.go` embeds the SQL files, so the server still ships as one file. golang-migrate runs as a library with its pgx driver, which avoids lib/pq.
- **`.env` is loaded by the Makefile**, not by the server. The server reads only environment variables. `make` copies `.env.example` to `.env` if there is none.
- **The database name is checked at startup.** The server and its commands refuse a `DATABASE_URL` whose database does not start with `ticket_booking_`.
- **`internal/testutil`** is an extra folder. It connects tests to the test databases and refuses any others.
- **Error codes the plan does not list:** 404 `not_found` for an unknown address or ID, and 500 `internal_error` for a crash in a handler. Postgres and Redis failures are always 503 `try_again`.
- **Request logs leave out the query string and IP address.**

## Phase 2

- **Shows that have started are not listed.** `GET /events/{id}/shows` returns only shows still to come.
- **The seat map carries the show's details** (event, venue, layout and time), so a page can be drawn from one answer.
- **The seed starts tomorrow**, in the venue's own time zone, so all seven days are always bookable. Running it again adds only what is missing. It refuses to run in production.
- **Unknown IDs are never cached**, so a new show can be opened at once if someone has its address.
