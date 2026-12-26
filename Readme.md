# Ticket Booking System

Book numbered seats for any event: films, plays, concerts, stadium matches and more.

You pick an event, choose your seats on a live map, and book them. The map updates while you watch, so you can see seats go as other people take them.

The hard part is fairness under pressure. When a popular event opens, people all over the world may tap the same seat in the same moment, and only one of them can get it. This project is built around that promise: **no seat is ever sold twice.**

> **Status:** the first version is built. Prices are shown, but payment is not part of this version.

## How it works

1. Browse events and open a seat map. No login needed.
2. Tap your seats and log in with your phone number and a one-time code.
3. The seats are held for you for 10 minutes while you finish.
4. Confirm, and they are yours. If the time runs out, they go back to everyone else.

Redis answers "is this seat free?" almost instantly. Postgres makes the final check on every booking.

``` text
Browser (React, Vite, TypeScript)
   |  HTTPS: actions
   |  WebSocket: live map
   v
Go server 1, 2 ... N (each with an in-memory cache)
   |                                  |
   v                                  v
Redis                              Postgres
holds, sessions, limits            bookings: the truth
```

## How we stop double booking

"Check that the seat is free, then book it" is two steps. Two people can both check, both see a free seat, and both book it. That is a race condition. So we check and take the seat in **one step that cannot be split**, and we do it twice: first in Redis, then in Postgres.

**Redis makes it fast. Postgres makes it right.**

### Two people tap the same seat

```mermaid
sequenceDiagram
    actor A as User A
    actor B as User B
    participant API as Go servers
    participant R as Redis
    participant P as Postgres

    Note over A,P: Wall 1: only one person can hold the seat
    par At the same moment
        A->>API: Hold seat 12
        API->>R: Run hold.lua for A
    and
        B->>API: Hold seat 12
        API->>R: Run hold.lua for B
    end
    Note over R: Runs one script at a time,<br/>so one of them is always first
    R-->>API: A: OK, held for 10 minutes
    API-->>A: 200, the seat is yours for now
    R-->>API: B: TAKEN
    API-->>B: 409, choose another seat

    Note over A,P: Wall 2: only one booking can exist for the seat
    A->>API: Confirm booking
    API->>R: confirm_begin.lua: does A still hold it?
    R-->>API: Yes, with at least 30 seconds left
    API->>P: Insert the booking and its seats in one transaction
    P-->>API: Saved, UNIQUE (show_id, seat_id) allows it
    API->>R: confirm_finish.lua: mark the seat as booked
    API-->>A: 201, booked
```

### If Redis fails

Redis keeps holds in memory, so it can lose them. Then two people could each be told that they hold the same seat. Postgres still accepts only one of them:

```mermaid
flowchart TD
    A["User A confirms seat 12"] --> T{"Postgres: is this show and seat<br/>already in booking_seats?"}
    B["User B confirms seat 12"] --> T
    T -->|"No: the first insert wins"| W["Booking saved<br/>201"]
    T -->|"Yes: one_booking_per_seat refuses it"| L["Whole booking rolled back<br/>409, choose another seat"]
```

If both inserts arrive together, Postgres makes the second one wait until the first is finished, then refuses it.

### What protects against what

| What could go wrong | What stops it | Where |
|---|---|---|
| Two people tap the same seat at once | A Lua script checks and takes all the seats in one step: all of them or none | [`hold.lua`](ticket-apis/internal/hold/hold.lua) |
| The 10 minutes run out while the booking is being saved | Before saving, the script checks the hold and makes sure at least 30 seconds are left | [`confirm_begin.lua`](ticket-apis/internal/hold/confirm_begin.lua) |
| Redis loses its data, or our code has a bug | The `one_booking_per_seat` rule: `UNIQUE (show_id, seat_id)` | [`000001_schema.up.sql`](ticket-apis/migrations/000001_schema.up.sql) |
| A double click or a retry sends the same booking twice | An `Idempotency-Key` and one booking per hold: the second request gets the first booking back | [`booking.go`](ticket-apis/internal/booking/booking.go) |
| A server stops halfway through a booking | Every server checks once a second for unfinished holds, and asks Postgres whether they were booked | [`sweeper.go`](ticket-apis/internal/hold/sweeper.go) |

Tests run these races against real Redis and Postgres: 2,000 people going for the same two seats, 3,000 people fighting for 100 seats, and the same kind of fight while Redis is wiped again and again. See [`hold_test.go`](ticket-apis/internal/hold/hold_test.go) and [`booking_test.go`](ticket-apis/internal/booking/booking_test.go).

## Run it locally

You need Go 1.27 or later, Node.js 22.12 or later, and Postgres 17 and Redis, both already running on this machine.

**First time only.** In `ticket-apis/`, create the databases and tables and add sample events:

```bash
cd ticket-apis
make db
make migrate
make seed
```

This also creates `ticket-apis/.env` from `.env.example`. The defaults work as they are. After pulling new changes, run `make migrate` again.

**Every time.** Use two terminals, both starting from the main folder.

Terminal 1, the backend on port 8080:

```bash
cd ticket-apis
make run
```

Terminal 2, the frontend on port 5173:

```bash
cd ticket-dash
npm install
npm run dev
```

Then open <http://localhost:5173>. The API page is at <http://localhost:8080/docs>.

To log in, enter any phone number in the form `98XXXXXXXX`. With the default settings no SMS is sent: the login code is printed in the backend's terminal.

Press `Ctrl+C` in each terminal to stop.

## What is in each folder

| Folder or file | What it contains |
|---|---|
| [`ticket-apis/`](ticket-apis/README.md) | The backend: Go server, database changes, Redis scripts and tests |
| [`ticket-dash/`](ticket-dash/README.md) | The frontend: the React site where customers browse events and book seats |
| [`Plan.md`](Plan.md) | The full build plan: decisions, database, API and build phases |
| [`CLAUDE.md`](CLAUDE.md) | Working rules for the AI that builds the project |
| `.claude/` | Safety settings for Claude Code |
