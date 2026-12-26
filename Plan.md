# Ticket Booking System: Build Plan

This is the build plan. `Readme.md` says what the project is and shows how the parts connect. The working rules are in `CLAUDE.md`. Payment is out of scope for now.

### Words used here

| Word | Meaning | Cinema | Stadium |
|---|---|---|---|
| Event | What people come to see | A film | A match or concert |
| Venue | The place | A cinema | The stadium |
| Layout | One seating arrangement in a venue | Screen 2 | Football layout |
| Show | One event, in one layout, at one time | Friday 7 pm | Saturday 3 pm kick-off |
| Seat | One numbered place in a layout | Row A, seat 12 | North Stand, row A, seat 12 |
| Price group | Seats of one layout that cost the same | VIP, $100 | Front row, $50 |

**Keep it general.** Use these words in tables, code, API paths and pages. Never write code that depends on the kind of event. `category` is only for labels and filters.

## 1. The parts

Redis and Postgres are separate servers. Every Go server is an identical copy that keeps nothing important in its own memory, so a busy night is handled by adding copies.

| Part | Its job | If it is wrong or stale |
|---|---|---|
| Postgres | The permanent record. Has the final say on every booking. | Never allowed. |
| Redis | Fast yes or no on seat holds. Also sessions, rate limits and messages between Go servers. | Someone may lose a hold. No seat is sold twice. |
| In-memory (Go) | Copies of events, shows and seat layouts for 60 seconds, plus the list of open WebSockets. | A new event shows up a minute late. |
| WebSocket | Turns seats grey on other screens as they are taken. | The map looks old until it refreshes. The hold request still gets the right answer. |

## 2. The core idea

“Check if the seat is free, then book it” is two steps. Two people can both check, both see free, and both book. So checking and taking must be one step that cannot be split.

We do this twice. Redis does it first, in about a millisecond, so nearly everyone gets an instant answer. Postgres does it again with a unique rule on show and seat, so even a bug or a Redis failure cannot sell a seat twice. **Redis makes it fast. Postgres makes it right.**

People only ever wait for others who want the same seat. Someone booking seat 40 never waits for someone booking seat 12.

## 3. Decisions, and what lost

| Choice | Considered instead | Why |
|---|---|---|
| **Go** backend | Node.js | Go handles huge numbers of requests at once cheaply and ships as one file. Node is quicker to build with and easier to hire for, but one heavy task on its main thread makes everyone wait. |
| **Standard library** `net/http` | chi, or a larger framework | About a dozen endpoints. The built-in router is enough. |
| **pgx** with `pgxpool`, plain SQL | sqlc, GORM, lib/pq | GORM hides the one query that must be exactly right. lib/pq is in maintenance mode. sqlc is good but adds a build step. |
| **golang-migrate** | goose, SQL run by hand | Tracks which changes each database already has. Goose is just as good, so we picked one. |
| **go-redis**, one Redis server | Redis with Sentinel failover | Simplest start. We assume Redis stays up for now. See section 12. |
| **Native Postgres 17 and Redis** from Homebrew | Docker containers | Uses less memory on this Mac, and a separate database per project keeps things apart. Docker would pin exact versions and be easier to wipe. |
| **10-minute hold** in Redis | Lock in Postgres only; hold with no time limit | Postgres alone is correct but would take the whole rush. With no limit, an idle tab blocks seats forever. |
| **Lua scripts** for holds | One Redis command per seat | You get seats 12 and 13 together or neither. |
| **HTTPS for actions, WebSocket for watching** | WebSocket for everything; polling | If the socket drops, booking still works. |
| **One WebSocket** per open seat map | Separate sockets for guests and members | Everyone sees the same map. |
| **Phone number and one-time code** | Password sign-up; no login | A hold needs an owner. Without login, a bot opens a thousand sessions and holds the whole venue. Passwords add friction. |
| **Aakash SMS** for login codes | Other SMS providers | Suneel’s choice. A Nepali provider with a simple API. |
| **Login when a seat is tapped** | Login at the start | People can browse everything first. |
| **httpOnly cookie**, SameSite | Token in localStorage | Any script on the page can read localStorage. |
| **Sliding-window** rate limits | Fixed one-minute counter | A fixed counter lets a double burst through where two minutes meet. |
| **React, Vite, TypeScript** | Next.js | Next.js helps event pages show up on Google. We chose to skip that for now. |
| **coder/websocket** | gorilla/websocket | Both were named and either works. This one takes Go contexts directly. |
| **OpenAPI file with Swagger UI** | swag comments in Go code; no API docs | One file describes the API, the browser can try it, and React gets its types from it. Comments in code grow long and get forgotten. |
| **k6** for load tests | A test program in Go | Made for this job, free, and scripts are plain JavaScript. |
| **Random session token**, stored in Redis | JWT | Can be cancelled at once, and Redis is already there. |

## 4. Repository layout

``` text
ticket-booking/
  Readme.md            what the project is
  Plan.md              this plan
  CLAUDE.md            working rules
  DECISIONS.md         choices made while building
  ticket-apis/         BACKEND: Go
    go.mod  Makefile  .env.example
    cmd/server/        main.go: config, clients, routes, shutdown
    internal/api/      handlers, middleware, JSON errors
    internal/auth/     codes, sessions, SMSSender and its two versions
    internal/catalog/  events, venues, shows, layouts, in-memory cache
    internal/hold/     hold service, sweeper, *.lua (go:embed)
    internal/booking/  booking transaction
    internal/live/     WebSocket hub, Redis pub/sub, presence
    internal/docs/     openapi.yaml and the Swagger UI files (go:embed)
    migrations/        golang-migrate files
    loadtest/          k6 script (phase 8)
  ticket-dash/         FRONTEND: React, Vite, TypeScript
    package.json  vite.config.ts
    src/api/           typed API calls and the live socket
    src/pages/         events, shows, seat map, my tickets
    src/seatmap/       seat-map reducer, its tests, seat components
    src/components/    login dialog, countdown, shared pieces
```

Elsewhere in this plan, `cmd/`, `internal/`, `migrations/`, `loadtest/` and every `make` command mean the ones inside `ticket-apis`. The two share no code and meet only through the API in section 8.

### Local setup: native servers, no Docker

Postgres 17 and Redis are already installed with Homebrew and running on this Mac.

``` text
APP_ENV=development
HTTP_ADDR=:8080
ALLOWED_ORIGINS=http://localhost:8080,http://localhost:8081,http://localhost:5173
DATABASE_URL=postgres://localhost:5432/ticket_booking_dev?sslmode=disable
TEST_DATABASE_URL=postgres://localhost:5432/ticket_booking_test?sslmode=disable
REDIS_URL=redis://localhost:6379/0
REDIS_PREFIX=ticket_booking:
TEST_REDIS_URL=redis://localhost:6379/1
TEST_REDIS_PREFIX=ticket_booking_test:
SMS_PROVIDER=console
AAKASH_SMS_URL=https://sms.aakashsms.com/sms/v3/send
AAKASH_SMS_TOKEN=
```

- **Check first.** `redis-cli ping` should print PONG. `psql -d postgres -c "SHOW server_version"` should start with 17. If `psql` is not found, use the one in `$(brew --prefix postgresql@17)/bin`.
- **Create two databases** if they do not exist: `ticket_booking_dev` for running the app and `ticket_booking_test` for automated tests.
- **Login.** Homebrew normally makes the Mac user name the Postgres user, with no password, so the URLs name no user. If that fails, stop and ask Suneel.
- **Redis prefix.** Put `REDIS_PREFIX` in front of every key and every pub/sub channel. Database numbers alone are not enough, because pub/sub ignores them. Key names elsewhere in this plan are written without the prefix.
- **Cleaning up tests.** Tests clear Redis database 1 with `FLUSHDB`. They must refuse to start unless the Postgres database name ends in `_test`.

## 5. Postgres

There is no “status” column on a seat. A seat is booked if a row in `booking_seats` says so. The final check is therefore one insert that either works or fails.

``` sql
CREATE TABLE users (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  phone      text NOT NULL UNIQUE,            -- E.164, e.g. +97798...
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE events (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  category     text NOT NULL,                 -- film, play, concert, sport...
  title        text NOT NULL,
  description  text NOT NULL DEFAULT '',
  duration_min int  CHECK (duration_min > 0), -- empty if not known
  image_url    text
);
CREATE TABLE venues (
  id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text NOT NULL,
  city     text NOT NULL,
  timezone text NOT NULL                      -- e.g. Asia/Kolkata
);
CREATE TABLE layouts (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  venue_id  bigint NOT NULL REFERENCES venues(id),
  name      text NOT NULL,                    -- Screen 2, Football layout
  UNIQUE (venue_id, name)
);
CREATE TABLE seats (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  layout_id bigint NOT NULL REFERENCES layouts(id),
  section   text NOT NULL DEFAULT '',         -- North Stand, Balcony; '' if none
  row_label text NOT NULL,
  number    int  NOT NULL,
  UNIQUE (layout_id, section, row_label, number),
  UNIQUE (id, layout_id)
);
CREATE TABLE shows (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  event_id  bigint NOT NULL REFERENCES events(id),
  layout_id bigint NOT NULL REFERENCES layouts(id),
  starts_at timestamptz NOT NULL,
  UNIQUE (layout_id, starts_at),
  UNIQUE (id, layout_id)
);
CREATE INDEX shows_event_time ON shows (event_id, starts_at);

CREATE TABLE bookings (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id         bigint NOT NULL REFERENCES users(id),
  show_id         bigint NOT NULL REFERENCES shows(id),
  hold_id         uuid   NOT NULL,
  idempotency_key uuid   NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT bookings_hold_once UNIQUE (hold_id),
  CONSTRAINT bookings_idem_once UNIQUE (user_id, idempotency_key),
  UNIQUE (id, show_id)
);
CREATE INDEX bookings_user_time ON bookings (user_id, created_at DESC);

CREATE TABLE booking_seats (
  booking_id bigint NOT NULL,
  show_id    bigint NOT NULL,
  layout_id  bigint NOT NULL,
  seat_id    bigint NOT NULL,
  PRIMARY KEY (booking_id, seat_id),
  -- THE LAST WALL: one show, one seat, one booking.
  CONSTRAINT one_booking_per_seat UNIQUE (show_id, seat_id),
  FOREIGN KEY (booking_id, show_id) REFERENCES bookings (id, show_id),
  FOREIGN KEY (show_id, layout_id)  REFERENCES shows (id, layout_id),
  FOREIGN KEY (seat_id, layout_id)  REFERENCES seats (id, layout_id)
);
```

### Prices

Migration `000002` adds prices. Every seat belongs to one group in `price_groups`, which has a name and a price in US cents and belongs to a layout. `booking_seats` keeps the price each seat was booked at, so a later change never alters a ticket.

In the sample data, in each section: the middle 60% of the first two rows is VIP at $100, the rest of the first three rows is Front row at $50, and every other seat is General at $10.

### Rules for using it

- Create one `pgxpool` at startup with at most 20 connections per Go server.
- Every query takes a `context` with a time limit: 2 seconds for the booking, 1 second for reads. On timeout return 503. Without limits, slow requests pile up until the server chokes.
- Insert seats in order of `seat_id`, so two bookings can never deadlock.
- Every schema change is a new numbered migration file.

## 6. From tap to ticket

### Step 1. Tap a seat

If the user is logged out, the page remembers the seats, opens the login dialog, and sends the hold itself as soon as login succeeds. Nothing is held before login. If the seats went in the meantime, say “Sorry, those just went” and let them choose again.

### Step 2. Hold

The browser sends the full list of seats wanted. Go checks that they belong to this show, then runs `hold.lua`.

- Changing seats keeps the same hold and the original end time, so nobody can hold seats forever by swapping.
- At most 6 seats per hold, and one hold per user per show.
- The script also refuses seats already booked. Without this, Redis would happily hold a sold seat, because holds are deleted after booking. The list of booked seats lives in `booked:<show>`.
- If the script answers `NOT_READY`, load that show’s booked seats from Postgres, `SADD` them, then set `booked_ready:<show>`, and try once more. Give both keys the same expiry: one day after the show starts.

### Step 3. Pay

Out of scope. The page shows a “Confirm booking” button with the countdown.

### Step 4. Confirm

1.  Look for a booking by this user with the same `Idempotency-Key`, or with the same hold. If there is one, run `confirm_finish.lua` with `booked` again and return that booking. Do this first, because after a success the hold is gone. If the key was used for a different hold, return 422.
2.  Run `confirm_begin.lua`. It checks the seats are still this user’s and guarantees at least 30 more seconds, so the timer cannot run out mid-write. If it says `EXPIRED`, return 410.
3.  In one transaction, insert the booking and its seats.
4.  On success, run `confirm_finish.lua` with `booked`. This turns the seats red on every screen.
5.  If `one_booking_per_seat` is violated, roll back, reload the booked list from Postgres, run `confirm_finish.lua` with `failed`, release the hold and return 409.
6.  If `bookings_idem_once` or `bookings_hold_once` is violated, the same request ran twice at once. Roll back and return the booking that won.
7.  On a timeout or lost connection, do not guess. Return 503, and the browser retries with the same key.

### Step 5. Clean up

When a Redis timer runs out, nobody is told. So every Go server runs `sweep.lua` once a second to announce freed seats. It returns any hold that expired while being confirmed. For those, look in Postgres by `hold_id`, then call `confirm_finish.lua` with `booked` or `failed`.

## 7. Live seat map

### Messages

Each change carries a number that goes up by one per show: `{"seq":41,"held":["12","13"]}`, or `released`, or `booked`. Redis pub/sub passes it to every Go server, and each server sends it to its own viewers. Never include who holds a seat.

### Never show a wrong map

1.  Open the socket and keep incoming messages in a queue.
2.  Fetch the seat map over HTTPS. It includes its own `seq`.
3.  Drop queued messages with a `seq` at or below that, then apply the rest.
4.  If a number is skipped, or the socket reconnects, start again from step 1.

Read the map’s `seq`, held seats and booked seats inside one Lua script, so they all describe the same moment. If `booked_ready` is missing, load it first as in section 6.

### When someone leaves

| What happened | What the page sends | What the server does |
|---|---|---|
| Tab closed | `leaving`, on the `pagehide` event | Frees seats after 60 seconds |
| Switched to another app | `hidden`, on `visibilitychange` | If the socket then drops, waits 3 minutes |
| Network lost | Nothing | Frees seats after 60 seconds |
| Came back in time | Reconnects | Restores the original timer |
| Closed one of two tabs | `leaving` | Nothing: the other tab is still open |
| Phone or Go server died | Nothing | The 10-minute timer is the backup |

- Closing a tab also fires “hidden” first, so the last message received decides. Both messages are best effort.
- The socket works for guests. If a session cookie is present, the server also learns whose hold this is, which it needs to free seats early. After login the page reopens the socket so the cookie is picked up.
- `presence.lua` does all of this. Run it only for logged-in users. The server pings every 25 seconds and treats two missed replies as a drop.

## 8. API

All paths start with `/api/v1`. IDs are strings in JSON. Times are UTC in ISO 8601.

| Endpoint | Login | What it does |
|---|---|---|
| `POST /auth/otp/send` | No | `{phone}`. Returns 202 once the SMS is accepted, with the same answer whether or not the number has an account. |
| `POST /auth/otp/verify` | No | `{phone, code}`. Creates the account if new, and sets the session cookie. |
| `GET /auth/me` | Yes | Who am I? 401 if logged out. |
| `POST /auth/logout` | Yes | Deletes the session. |
| `GET /events?category=` | No | List of events. The category is optional. |
| `GET /events/{id}/shows?city=&date=` | No | Venues and show times. The date is local to the venue. |
| `GET /shows/{id}/seats` | No | Every seat with its section, row, number, price group, price and status (free, held or booked) and `seq`. |
| `PUT /shows/{id}/hold` | Yes | `{seat_ids}`, the full list. Returns `hold_id`, `seat_ids`, `expires_at`, `server_time`. |
| `GET /shows/{id}/hold` | Yes | My current hold, so a page reload can restore it. |
| `DELETE /shows/{id}/hold` | Yes | Give the seats back now. |
| `POST /bookings` | Yes | `{hold_id}` with an `Idempotency-Key` header (a UUID). |
| `GET /bookings` | Yes | My tickets, each seat with the price it was booked at. |
| `GET /shows/{id}/live` | Optional | The WebSocket. |

For the release endpoint, write a short Lua script that deletes the caller’s own hold and publishes `released`, and refuses while `confirming` is set.

### Swagger

`internal/docs/openapi.yaml` (OpenAPI 3) describes every HTTP endpoint above, with its inputs, answers, errors and a realistic example of each. In development, the server shows it as a Swagger page at `http://localhost:8080/docs`, where each endpoint can be tried from the browser.

- Both `/docs` and the raw file at `/docs/openapi.yaml` exist only when `APP_ENV=development`. Otherwise they return 404.
- Keep a pinned copy of the `swagger-ui-dist` files in `internal/docs/`, so the page works offline. Do not load them from another site.
- Write each endpoint into the file in the same step that builds it. Never list one that does not work yet.
- To log in on the page: run “send code”, copy the code from the server log, then run “verify code”. The browser keeps the cookie, so every later request is logged in. The Authorize button is not needed, so do not add one.
- A test loads the file with `kin-openapi` (used in tests only), checks that it is valid, and fails if its endpoints differ from the server’s routes. Leave out the WebSocket and the docs routes, which Swagger cannot try.

### Errors

Every error looks like `{"error":{"code":"seats_taken","message":"...","seat_ids":["13"]}}`.

| Status | Code | When |
|---|---|---|
| 400 | `invalid_request` | Bad input, no seats, a repeated seat, more than 6 seats, or a seat not in this show |
| 401 | `login_required` | No valid session |
| 409 | `seats_taken` | Someone else has one of the seats |
| 409 | `booking_in_progress` | Changing seats while a booking is being confirmed |
| 410 | `hold_expired` | The timer ran out |
| 422 | `key_reused` | Same idempotency key, different hold |
| 429 | `too_many_requests` | Rate limit hit; includes a `Retry-After` header |
| 503 | `try_again` | Redis, Postgres or the SMS provider is slow or down |

## 9. Login and limits

### One-time code

- 6 random digits, valid for 5 minutes, used once. Redis stores only an HMAC of the code.
- Five wrong tries cancel the code. Count and check in one Lua script, so parallel guesses cannot slip past.
- Accept Nepal mobile numbers only for now: +977, then 10 digits starting with 96, 97 or 98. Refuse anything else with 400 before sending.

### Sending the SMS

Define an `SMSSender` interface with two versions, chosen by `SMS_PROVIDER`:

- `console` prints the code to the server log. This is the default for development. The server must refuse to start with it when `APP_ENV=production`.
- `aakash` sends a real SMS. The server must refuse to start with it if `AAKASH_SMS_TOKEN` is empty.

Aakash SMS, API v3 ([documentation](https://aakashsms.com/documentation/)):

- `POST` to `AAKASH_SMS_URL` as a form (`application/x-www-form-urlencoded`) with `auth_token`, `to` and `text`. The API also accepts GET. Never use it, because the token would end up in URLs and logs.
- `to` is the 10-digit number without +977. Remove the country code only after checking that it is 977. Otherwise a foreign number could turn into a stranger’s number in Nepal.
- `text` is `Your ticket booking code is 123456. It expires in 5 minutes.` Keep it to plain English letters and under 160 characters, so it stays one SMS.
- Success means `error` is false **and** the number is listed in `data.valid`. A number in `data.invalid` is a failure even when `error` is false.
- On an error, `data` is an empty list instead of an object. Read `error` first, then decode `data`.
- Success only means the SMS was queued, not that it arrived.
- Wait at most 5 seconds and never retry automatically, because a retry can send and charge twice.
- If sending fails, delete the stored code, log the reason without the code, token or full number, and return 503 `try_again`. Log “Not enough balance.” as an error that needs attention: nobody can log in until the account is topped up.

### Session

- A 32-byte random token. Redis stores its SHA-256 for 30 days. Cookie: `HttpOnly; Secure; SameSite=Lax; Path=/`. Leave out `Secure` only when `APP_ENV=development`, because Safari refuses secure cookies on plain `http://localhost`.
- Serve the site and API from one address (use the Vite proxy in development). Refuse any POST, PUT, DELETE or WebSocket request whose `Origin` is not in `ALLOWED_ORIGINS`.

### Sliding-window limits

| What | Counted by | Limit |
|---|---|---|
| Send code | Phone number | 3 per 10 minutes |
| Send code | IP address | 30 per 10 minutes |
| Verify code | IP address | 60 per 10 minutes |
| Browsing | IP address | 600 per minute |
| Hold and release | User | 20 per minute |
| Confirm booking | User | 10 per minute |

These numbers are starting points, set in config. IP limits stay loose on purpose: a home or mobile provider can put hundreds of real people behind one address. After login, always count by user.

Get the address from `RemoteAddr`. Read `X-Forwarded-For` only when the request came from our own load balancer, and take the right-most address that is not ours. Anyone can fake the rest.

## 10. React app

React Router for pages, `fetch` for requests, `useReducer` for the seat map, CSS modules for styling, Vitest for tests. No other state library.

- **Never trust the screen.** A tapped seat shows “picking”. It turns green only when the server says yes.
- **One request at a time.** If the user taps more seats while a hold is in flight, send the newest list when it returns.
- **Mine or taken?** A seat is mine if it is in my current hold. Live messages say only “held”.
- **Countdown.** Work it out from `expires_at` and `server_time`, and recalculate when the page wakes. Never run a separate ten-minute clock: sleeping tabs pause it and phone clocks drift.
- **Reconnect.** Fetch the whole map again, every time. Wait a little longer after each failed try, with some randomness, so thousands of phones do not return together.
- **Confirm.** Create the idempotency key once per hold and reuse it on every retry.
- **Accessibility.** Seats are real buttons with labels such as “North Stand, row A, seat 12, free”. Leave the section out if it is empty. Never rely on colour alone.

## 11. Build phases

### Phase 1. Skeleton

1.  In `ticket-apis`, run `go mod init` and create its folders from section 4. Leave `ticket-dash` alone until phase 7.
2.  Follow “Local setup” in section 4: check both servers answer, then write `make db`, which creates the two databases if they are missing.
3.  Write a config loader that reads environment variables and stops with a clear message if one is missing. Add `.env.example` with the section 4 values, and keep `.env` out of git.
4.  In `main.go`, create one `pgxpool` and one go-redis client. Pass them in; no global variables.
5.  Add `GET /healthz`, request logging and the JSON error helper from section 8.
6.  Add the Swagger page from section 8, listing only `/healthz` for now, and its test.
7.  Shut down cleanly on SIGTERM: stop taking requests, finish open ones, close both clients.
8.  Write the Makefile: `db`, `migrate`, `seed`, `run`, `test`.

**Done when:** `make db migrate run` works, running `make db` twice changes nothing, /healthz returns 200 only when both databases answer, and `/healthz` can be tried at `http://localhost:8080/docs`.

### Phase 2. Schema and browsing

1.  Copy the section 5 schema into migration `000001`, and write its down file.
2.  Write the seed: one cinema with 2 layouts of 100 seats, and one stadium with a layout of 4 sections of 100 seats. Add 2 films, a concert and a match, with 7 days of shows.
3.  Build `GET /events`, then `GET /events/{id}/shows`.
4.  Build `GET /shows/{id}/seats` with every seat free for now.
5.  Add the 60-second in-memory cache for events, venues, shows and layouts. Never cache seat status.

**Done when:** Migrations run up, down and up again. The seat map returns 100 seats for a cinema show and 400 in 4 sections for a stadium show, all free.

### Phase 3. Login and rate limiting

1.  Write the `SMSSender` interface, then the `console` and `aakash` versions from section 9.
2.  Check phone numbers and store them in the +977... form.
3.  Add `ratelimit.lua` from appendix A and the middleware that uses it.
4.  Build `/auth/otp/send`, then `/auth/otp/verify`.
5.  Add sessions, the cookie, the login check, `/auth/me` and `/auth/logout`.
6.  Add the Origin check.
7.  Add `make sms-test PHONE=98...`, which sends one real SMS. Only Suneel runs it.

**Done when:** Tests cover: wrong code five times, expired code, code reused, limit hit returns 429 with Retry-After, JavaScript cannot read the cookie. Against a fake Aakash server: success, bad token, no balance, number in `invalid`, and a timeout. Tests never send a real SMS.

### Phase 4. Holds

1.  Copy the appendix A scripts into `internal/hold/` and load them with `go:embed`.
2.  Write the loader that fills `booked:<show>` from Postgres.
3.  Build `PUT`, then `GET`, then `DELETE /shows/{id}/hold`.
4.  Write the script that reads the seat map in one go, and use it in `GET /shows/{id}/seats`.
5.  Start the one-second sweeper in `main.go`.
6.  Apply the hold rate limit.

**Done when:** 2,000 goroutines hold seats 12 and 13 at once: exactly one succeeds. An expired hold frees its seats within two seconds.

### Phase 5. Bookings

1.  Write the booking transaction as one function. Return a different Go error for each named constraint.
2.  Build `POST /bookings` by following section 6, step 4, line by line.
3.  Teach the sweeper to settle holds that expired while confirming.
4.  Build `GET /bookings`, newest first.

**Done when:** 3,000 users fight for 100 seats: no seat is sold twice. The same request sent 20 times at once makes one booking. Killing the server between commit and confirm_finish still ends with the seat shown as booked.

### Phase 6. Live seat map

1.  Write the hub: a list of open sockets per show.
2.  Subscribe to a show’s Redis channel when its first viewer arrives, and unsubscribe when the last one leaves.
3.  Give each socket a small send queue. If it fills up, close that socket; the page will reconnect.
4.  Add ping and pong.
5.  Add `presence.lua` with the `hidden` and `leaving` messages.
6.  Add `make run2`, which starts a second Go server on port 8081, for the test.

**Done when:** With two Go servers running, a hold made through one appears in a browser on the other. Closing one of two tabs frees nothing. Closing the last one frees the seats after 60 seconds.

### Phase 7. React app

1.  In `ticket-dash`, create the Vite app with TypeScript in strict mode. Keep the README that is there. Proxy `/api`, WebSockets included, to the Go server on port 8080.
2.  Generate TypeScript types from `../ticket-apis/internal/docs/openapi.yaml` with `openapi-typescript`, as an npm script. Write one file for all API calls that uses them.
3.  Build the event list with a category filter, then the page of shows for one event.
4.  Write the seat-map reducer and its tests before drawing anything.
5.  Draw the seat map, grouped by section and row, and connect the hold request.
6.  Connect the live socket, following “Never show a wrong map” in section 7.
7.  Add the login dialog that remembers tapped seats.
8.  Add the countdown, the confirm button and the tickets page.

**Done when:** Tap 12 and 13 while logged out, log in, and both seats are held without tapping again. Drop the network and restore it: the map is correct.

### Phase 8. Load test

1.  Install k6. Write `loadtest/booking.js`.
2.  Add a Makefile command that creates test users and sessions and saves the cookies to `loadtest/sessions.json` for k6 to read. It must refuse to run in production.
3.  Simulate browsing first, then holds, then the full path to a booking.
4.  Raise the number of users step by step until something slows down. Have k6 report p50, p95 and p99 times and the error rate. A 409 for a taken seat is a normal answer, not an error.
5.  After each run, query Postgres for any seat sold twice.
6.  Write the results in `ticket-apis/LOADTEST.md`.

**Done when:** Zero double bookings at every load level, and a short report naming what slowed down first.

## 12. Not now

Do not build these yet, and do not block them.

| Later | Why it will matter |
|---|---|
| Payment | Runs between hold and confirm. If payment succeeds but confirm returns 409 or 410, refund automatically. |
| Redis Sentinel or a managed Redis | A replica takes over if Redis dies; three watchers vote so one confused watcher cannot switch it. Until then, a Redis crash loses holds and logins but never double-books. |
| PgBouncer | 50 Go servers with 20 connections each is 1,000 connections, too many for Postgres. When added in transaction mode, check pgx’s prepared-statement settings. |
| Postgres read replicas | For events and show times only. Holds and bookings always use the main database. |
| Users worldwide | Put the site’s files and images on a CDN. Keep each show’s seats in one home region, the one nearest its venue, so there is always a single judge. Never let two regions accept bookings for the same show. |
| Very large seat maps | Load a big stadium one section at a time. Reading 50,000 seats in one Redis script would make everyone else wait. |
| Tickets without a seat | Standing areas need a count of places left, not a seat. This plan only sells numbered seats. |
| Login from other countries | Aakash’s v3 API takes 10-digit Nepal numbers. Add another `SMSSender` for other countries, and choose by country code. |
| Waiting room | For the biggest openings: a queue that lets people in by batches. |
| Monitoring | Holds per second, failed holds, Postgres speed. Needed before a real launch. |
| Privacy policy and legal check | Phone numbers and IP addresses can count as personal data under laws such as GDPR and India’s DPDP Act. Needed before launch. |
| Next.js | If search traffic to event pages becomes important. |

## Appendix A. Redis scripts

Tested under load against Redis 7.0 and Postgres 17. Use them unchanged.

Pass `REDIS_PREFIX` as `KEYS[1]`. For `ratelimit.lua`, `KEYS[1]` is the full counter key. The scripts build the other key names themselves, which is fine on one Redis server but would need changing for Redis Cluster. They need Redis 7 or later.

### hold.lua

``` lua
-- KEYS[1]: prefix   ARGV: show, user, new_hold_id, ttl_ms, seat_id...
local P = KEYS[1]
local show, user, id, ttl = ARGV[1], ARGV[2], ARGV[3], tonumber(ARGV[4])
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local booked, ptr = P .. 'booked:' .. show, P .. 'userhold:' .. show .. ':' .. user
local function seatkey(s) return P .. 'seat:' .. show .. ':' .. s end

if redis.call('EXISTS', P .. 'booked_ready:' .. show) == 0 then
  return {'NOT_READY'}
end
local mine = redis.call('GET', ptr)
if mine and redis.call('HEXISTS', P .. 'hold:' .. mine, 'confirming') == 1 then
  return {'CONFIRMING'}
end

-- 1. Check every seat before touching any of them.
local seats, want, taken = {}, {}, {}
for i = 5, #ARGV do
  local s = ARGV[i]
  local owner = redis.call('GET', seatkey(s))
  if redis.call('SISMEMBER', booked, s) == 1 or (owner and owner ~= mine) then
    taken[#taken + 1] = s
  end
  seats[#seats + 1] = s
  want[s] = true
end
if #taken > 0 then return {'TAKEN', cjson.encode(taken)} end

-- 2. Changing seats keeps the same hold and the ORIGINAL expiry.
local expires, released = now + ttl, {}
if mine then
  id = mine
  expires = tonumber(redis.call('HGET', P .. 'hold:' .. id, 'expires_at'))
  for _, s in ipairs(cjson.decode(redis.call('HGET', P .. 'hold:' .. id, 'seats'))) do
    if not want[s] then
      redis.call('DEL', seatkey(s))
      released[#released + 1] = s
    end
  end
end

-- 3. Take all seats.
for _, s in ipairs(seats) do
  redis.call('SET', seatkey(s), id, 'PXAT', expires)
end
redis.call('SET', ptr, id, 'PXAT', expires)
redis.call('HSET', P .. 'hold:' .. id, 'user', user, 'show', show,
  'seats', cjson.encode(seats), 'expires_at', expires)
redis.call('PEXPIREAT', P .. 'hold:' .. id, expires + 3600000)
redis.call('ZADD', P .. 'holds:expiry', expires, id)

local seq = redis.call('INCR', P .. 'seq:' .. show)
local ev = {seq = seq, held = seats}
if #released > 0 then ev.released = released end
redis.call('PUBLISH', P .. 'show:' .. show, cjson.encode(ev))
return {'OK', id, tostring(expires)}
```

### confirm_begin.lua

``` lua
-- KEYS[1]: prefix   ARGV: hold_id, user, grace_ms (30000)
local P = KEYS[1]
local id, user, grace = ARGV[1], ARGV[2], tonumber(ARGV[3])
local h = P .. 'hold:' .. id
if redis.call('HGET', h, 'user') ~= user then return {'EXPIRED'} end
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local show = redis.call('HGET', h, 'show')
local raw = redis.call('HGET', h, 'seats')
local seats = cjson.decode(raw)

-- The hold record outlives the hold, so ask the SEATS who owns them.
for _, s in ipairs(seats) do
  if redis.call('GET', P .. 'seat:' .. show .. ':' .. s) ~= id then
    return {'EXPIRED'}
  end
end

-- Never let the timer run out in the middle of the Postgres write.
local ptr = P .. 'userhold:' .. show .. ':' .. user
local till = math.max(now + grace,
  redis.call('PEXPIRETIME', P .. 'seat:' .. show .. ':' .. seats[1]))
for _, s in ipairs(seats) do
  redis.call('PEXPIREAT', P .. 'seat:' .. show .. ':' .. s, till)
end
redis.call('PEXPIREAT', ptr, till)
redis.call('ZADD', P .. 'holds:expiry', till, id)
redis.call('HSET', h, 'confirming', '1')
return {'OK', show, raw}
```

### confirm_finish.lua

``` lua
-- KEYS[1]: prefix   ARGV: hold_id, result ('booked' or 'failed')
local P = KEYS[1]
local id, result = ARGV[1], ARGV[2]
local h = P .. 'hold:' .. id
local show = redis.call('HGET', h, 'show')
if not show then return 0 end              -- already finished; safe to repeat
if result == 'failed' then
  redis.call('HDEL', h, 'confirming')
  return 1
end
local seats = cjson.decode(redis.call('HGET', h, 'seats'))
for _, s in ipairs(seats) do
  redis.call('SADD', P .. 'booked:' .. show, s)
  local k = P .. 'seat:' .. show .. ':' .. s
  if redis.call('GET', k) == id then redis.call('DEL', k) end
end
local ptr = P .. 'userhold:' .. show .. ':' .. redis.call('HGET', h, 'user')
if redis.call('GET', ptr) == id then redis.call('DEL', ptr) end
redis.call('DEL', h)
redis.call('ZREM', P .. 'holds:expiry', id)
local seq = redis.call('INCR', P .. 'seq:' .. show)
redis.call('PUBLISH', P .. 'show:' .. show, cjson.encode({seq = seq, booked = seats}))
return 1
```

### sweep.lua

``` lua
-- KEYS[1]: prefix
-- Every Go server runs this once a second. Returns holds that expired while
-- confirming: Go must look those up in Postgres, then call confirm_finish.
local P = KEYS[1]
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local unsure = {}
for _, id in ipairs(redis.call('ZRANGEBYSCORE', P .. 'holds:expiry',
                               '-inf', now, 'LIMIT', 0, 100)) do
  local h = P .. 'hold:' .. id
  if redis.call('HEXISTS', h, 'confirming') == 1 then
    unsure[#unsure + 1] = id
  else
    local show, raw = redis.call('HGET', h, 'show'), redis.call('HGET', h, 'seats')
    local free = {}
    for _, s in ipairs(raw and cjson.decode(raw) or {}) do
      -- Someone else may already hold it again: then say nothing.
      if redis.call('EXISTS', P .. 'seat:' .. show .. ':' .. s) == 0
         and redis.call('SISMEMBER', P .. 'booked:' .. show, s) == 0 then
        free[#free + 1] = s
      end
    end
    redis.call('ZREM', P .. 'holds:expiry', id)
    redis.call('DEL', h)
    if #free > 0 then
      local seq = redis.call('INCR', P .. 'seq:' .. show)
      redis.call('PUBLISH', P .. 'show:' .. show,
        cjson.encode({seq = seq, released = free}))
    end
  end
end
return unsure
```

### presence.lua

``` lua
-- KEYS[1]: prefix   ARGV: show, user, connection_id, 'join' or 'leave', grace_ms
local P = KEYS[1]
local show, user, conn = ARGV[1], ARGV[2], ARGV[3]
local conns = P .. 'conns:' .. show .. ':' .. user
local ptr = P .. 'userhold:' .. show .. ':' .. user
if ARGV[4] == 'join' then
  redis.call('SADD', conns, conn)
  redis.call('PEXPIRE', conns, 3600000)
else
  redis.call('SREM', conns, conn)
  if redis.call('SCARD', conns) > 0 then return 'OTHER_TAB' end
end
local id = redis.call('GET', ptr)
if not id then return 'NO_HOLD' end
local h = P .. 'hold:' .. id
if redis.call('HEXISTS', h, 'confirming') == 1 then return 'CONFIRMING' end

local till = tonumber(redis.call('HGET', h, 'expires_at'))
if ARGV[4] == 'leave' then                 -- shorten, never lengthen
  local t = redis.call('TIME')
  till = math.min(till, t[1] * 1000 + math.floor(t[2] / 1000) + tonumber(ARGV[5]))
end                                        -- join restores the full timer
for _, s in ipairs(cjson.decode(redis.call('HGET', h, 'seats'))) do
  redis.call('PEXPIREAT', P .. 'seat:' .. show .. ':' .. s, till)
end
redis.call('PEXPIREAT', ptr, till)
redis.call('ZADD', P .. 'holds:expiry', till, id)
return 'OK'
```

### ratelimit.lua

``` lua
-- KEYS[1]: counter, prefix included   ARGV: limit, window_ms, unique_request_id
local limit, window = tonumber(ARGV[1]), tonumber(ARGV[2])
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - window)
if redis.call('ZCARD', KEYS[1]) >= limit then
  local oldest = redis.call('ZRANGE', KEYS[1], 0, 0, 'WITHSCORES')
  return {0, tonumber(oldest[2]) + window - now}   -- blocked, retry after ms
end
redis.call('ZADD', KEYS[1], now, ARGV[3])
redis.call('PEXPIRE', KEYS[1], window)
return {1, 0}
```
