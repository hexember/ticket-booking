# ticket-apis: the backend

All backend code for the ticket booking system goes in this folder.

**Read `../Plan.md` first.** It is the full plan, and it wins if anything here disagrees with it.

## What goes here

- The Go server: HTTP endpoints, login, seat holds, bookings and the live WebSocket
- Postgres migrations and seed data
- Redis scripts (`.lua` files)
- Backend tests and the k6 load test
- `go.mod`, `Makefile` and `.env.example`

Section 4 of the plan lists the exact folders.

## What does not go here

- React, TypeScript, CSS or page code. That goes in `../ticket-dash`.

## Rules

- Run Go and `make` commands from this folder.
- Use the native Postgres 17 and Redis on this Mac. No Docker.
- Only touch Postgres databases whose names start with `ticket_booking_`.
- The server runs on port 8080, and every path starts with `/api/v1`.
- If you change an endpoint, update `internal/docs/openapi.yaml` and section 8 of the plan in the same change.
- With the server running, try the API in a browser at `http://localhost:8080/docs`.

Build phases: 1 to 6, then 8.
