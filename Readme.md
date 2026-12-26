# Ticket Booking System

Book numbered seats for any event: films, plays, concerts, stadium matches and more.

You pick an event, choose your seats on a live map, and book them. The map updates while you watch, so you can see seats go as other people take them.

The hard part is fairness under pressure. When a popular event opens, people all over the world may tap the same seat in the same moment, and only one of them can get it. This project is built around that promise: **no seat is ever sold twice.**

> **Status:** the first version is built. Payment is not part of it. See [`LOADTEST.md`](ticket-apis/LOADTEST.md) for how it behaves under load.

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
| [`ticket-apis/`](ticket-apis/README.md) | The backend: Go server, database changes, Redis scripts and load tests |
| [`ticket-dash/`](ticket-dash/README.md) | The frontend: the React site where customers browse events and book seats |
| [`Plan.md`](Plan.md) | The full build plan: decisions, database, API and build phases |
| [`CLAUDE.md`](CLAUDE.md) | Working rules for the AI that builds the project |
| `.claude/` | Safety settings for Claude Code |

## Built with

Go, Postgres 17, Redis, React, TypeScript and Vite. Section 3 of [`Plan.md`](Plan.md) explains why each was chosen.
