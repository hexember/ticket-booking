# Load test

Run on 25 December 2026, with everything on one laptop.

**No seat was sold twice at any level, from 100 to 8,000 users at once. The first thing to slow down was the queue for Redis, starting at about 4,000 users.**

## Results

Each run has three parts of 25 seconds: browsing, then holding seats and giving them back, then the whole path to a booking. Every virtual user waits about a second between steps, and half of them want the same show. Times are in milliseconds, for the third part, which is the heaviest.

| Users at once | Requests a second | p50 | p95 | p99 | Errors | Bookings | Seats sold twice |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | 138 | 1.6 | 3.6 | 4.8 | 0% | 946 | **0** |
| 500 | 636 | 1.0 | 3.5 | 13.4 | 0% | 2,954 | **0** |
| 1,000 | 1,172 | 1.0 | 3.9 | 19.3 | 0% | 3,727 | **0** |
| 2,000 | 2,173 | 0.8 | 15.5 | 40.7 | 0% | 3,921 | **0** |
| 4,000 | 3,705 | 118 | 244 | 297 | 0% | 3,960 | **0** |
| 6,000 | 3,765 | 691 | 894 | 1,018 | 0% | 3,974 | **0** |
| 8,000 | 3,507 | 1,522 | 1,992 | 2,181 | 0 to 3.6% | 3,981 | **0** |

- **Comfortable:** up to 2,000 users.
- **Slower, but everything works:** 4,000 to 6,000 users.
- **Past the limit:** 8,000 users. More users no longer means more requests answered. In two of three runs at this level, some requests waited longer than the time limit and got an error (3.64% and 3.14%). The third had none.

From 1,000 users up, almost every seat in the test data gets sold during a run. A 409 for a seat somebody else took is a normal answer, so it does not count as an error.

Browsing the lists of events and shows stays quick for longer, because each server keeps them in memory. At 8,000 users their p50 was under 2 ms.

## What slowed down first

**Requests waiting for their turn to talk to Redis.** The Go server has 100 connections to Redis. At 8,000 users a look inside the server showed all 100 waiting for an answer, and up to 5,000 more requests queueing for a free one. No request was waiting for a Postgres connection.

Would more connections fix it? One run with 400 of them says no: about 10% more requests a second, and errors went up to 12.6%. So the default stays. The limit is how fast this machine gets questions to Redis and back, and one booking path needs many of them: a login check, a limit check, then the seat scripts.

Postgres was never busy. Bookings reach it only after Redis has picked a winner.

If this is ever not enough, look at the number of Redis calls per request first.

## Read these numbers with care

- The load generator, the Go server, Postgres and Redis all ran on the same Apple M4 laptop (10 cores, 24 GB), with other programs open. At 8,000 users k6 used more processor time than the server it was testing. Separate machines would give different numbers.
- One Go server was running. Live map connections were not part of this test.
- 8,000 users with a second between steps is far from 8,000 clicks in the same instant. For that, `make test` has 2,000 buyers fight for one seat.

## Run it again

You need k6 (`brew install k6`). Start the server in one terminal:

```bash
make run
```

Run the test in another:

```bash
make loadtest VUS=1000
```

This creates test users, saves their logins to `loadtest/sessions.json` (never committed), frees the seats that earlier load tests took, runs k6, and then looks in Postgres for seats sold twice. It refuses to run unless `APP_ENV=development`. Use `USERS=100000` for 2,000 users or more, so that nobody reaches a per-user limit.
