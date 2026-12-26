# Decisions made while building

Choices the plan left open, in the order they came up. Each takes the simplest option.

## Prices

Suneel asked for these after the first version: VIP $100, Front row $50 and General $10.

- **Prices belong to a layout,** so every show in that layout costs the same. This is the simplest way to store fixed prices.
- **In the stadium, the VIP and Front row rule applies to each stand,** because each stand has its own first row.
- **Seats that existed before prices start as General at $10,** and so do the seats of old bookings. `make seed` then moves the sample seats to their groups.
- **Prices are shown, not charged.** Payment is still not part of this version.
- **A booking uses the price in Postgres at that moment.** The page can show an old price for up to a minute after a change, because layouts are cached.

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

## Phase 3

- **`OTP_HMAC_KEY` is a new setting.** An HMAC needs a secret, and a 6-digit code without one could be found by trying all million. Every Go server must share it. Production refuses the example value.
- **`TRUSTED_PROXIES` and `LIMIT_...` are new, optional settings** for our own load balancers and the rate limits.
- **Phone numbers must arrive as `+97798XXXXXXXX`.** The server does not guess a missing country code.
- **A wrong or expired code is 400 `invalid_request`,** with the same message for both.
- **A request from another site is 403 `origin_not_allowed`.** The plan says to refuse it but gives no status. A missing `Origin` is refused too.
- **`/auth/me`, `/auth/logout` and other reads count towards the browsing limit.**
- **The Aakash documentation site refuses automated reads,** so the client follows section 9 of the plan. It accepts any shape inside `data.valid` that contains the number. `make sms-test` is the first real check.

## Phase 4

- **No hold is 404 `not_found`** on `GET /shows/{id}/hold`. Releasing when you hold nothing is a plain 204.
- **A show that has started cannot be held.** It answers 400 `invalid_request`.
- **`booked:<show>` always contains the entry `-`.** Without it an empty list would not exist in Redis, and the first booking would create it with no expiry. No seat has that ID.
- **Shows more than a day old get a one-minute expiry** for their booked list, so their seat map still opens.
- **`server_time` comes from the Redis clock,** the same clock that set `expires_at`.
- **When a show is missing from Redis,** requests on one Go server share a single Postgres query.

## Phase 5

- **A new booking is 201. The same booking returned again is 200.**
- **One extra look in Postgres.** If `confirm_begin` says `EXPIRED`, the server looks for the booking once more before answering 410. Without this, a request that ran beside its twin could be told "expired" just after the twin had booked.
- **Confirming carries on if the browser disconnects.** Each step keeps its own time limit.
- **A booking whose `confirm_finish` fails is still a success.** Postgres has it, and the sweeper updates Redis.

## Phase 6

- **The page's messages are the plain words `hidden` and `leaving`.** After `leaving` the server closes the socket itself.
- **The socket opens only after Redis confirms the subscription.** A change can then never fall between opening the socket and fetching the map.
- **If the Redis subscription breaks,** the server closes that show's sockets, because messages may be lost. The pages reconnect and fetch the map again.
- **A user's connection is announced again every 20 minutes,** because `presence.lua` forgets connections after an hour.
- **`GET /shows/{id}/live` counts towards the browsing limit.**

## Phase 7

- **The type generator runs with its own TypeScript 5.** `openapi-typescript` does not support the current TypeScript 7, so `npm run types` runs a pinned generator beside it. The app itself uses TypeScript 7. Run it after every change to `openapi.yaml`.
- **The login dialog is not modal,** so a guest can tap seat 12, see the dialog, and still tap seat 13 before logging in.
- **If a hold is refused, the page goes back to the seats the user really holds.** It does not quietly try again with fewer seats.
- **If the socket cannot open at all,** the page still loads the map over HTTPS and booking works. It says the map may be out of date.
- **The socket is opened again** when the browser comes back online, or after more than 20 seconds in the background. A lost network does not close a socket by itself.
- **If my seats change and this page did not ask for it,** for example from another tab, the page asks the server for the current hold.
- **The countdown is measured from when the request left,** so it can end a moment early but never late.
- **Leaving the seat map for another page counts as closing it.** The seats are freed after 60 seconds, as in section 7.
