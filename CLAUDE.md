# Ticket booking

`Plan.md` is the plan. Read it before you start a phase. All its decisions are final.

## How to work

- Build the phases in section 11 in order. When a phase's "Done when" checks pass, show the test output and stop until Suneel says to go on.
- Do not suggest other technologies, or add features or libraries the plan does not mention.
- If something is missing, take the simplest option, note it in `DECISIONS.md`, and carry on.
- When you add or change an endpoint, update `ticket-apis/internal/docs/openapi.yaml` in the same step.
- After each step, run the tests and commit. Push only when asked.
- Keep it general: event, venue, layout, show, seat. No code that only works for films, or for any one kind of event.
- Use the current stable version of each library.
- Test against real Postgres and Redis, never mocks.

## Where code goes

- `ticket-apis/`: all backend code (Go, SQL, Redis scripts). Run `make` here.
- `ticket-dash/`: all frontend code (React, TypeScript). Run `npm` here.

## Never

- Touch a Postgres database whose name does not start with `ticket_booking_`. Other projects share this server.
- Stop, restart, upgrade or reconfigure Postgres or Redis. Ask Suneel.
- Use Docker.
- Run `FLUSHALL`, or `FLUSHDB` on any Redis database except 1.
- Edit a migration that has already run.
- Log login codes in production, or full phone numbers anywhere.
- Send a real SMS. Tests use a fake server, and Suneel runs `make sms-test` himself.
- Print, log or commit `AAKASH_SMS_TOKEN`. It lives only in `ticket-apis/.env`.
