# Ticket booking

`Plan.md` is the plan. Read it before you start a phase. All its decisions are final.

## How to work

- Build all the phases in section 11 in order, without waiting for approval between them. Follow "Pull requests" below.
- Do not suggest other technologies, or add features or libraries the plan does not mention.
- If something is missing, take the simplest option, note it in `DECISIONS.md`, and carry on.
- When you add or change an endpoint, update `ticket-apis/internal/docs/openapi.yaml` in the same step.
- After each step, run the tests and commit.
- Keep it general: event, venue, layout, show, seat. No code that only works for films, or for any one kind of event.
- Use the current stable version of each library.
- Test against real Postgres and Redis, never mocks.

## Pull requests

One branch and one pull request per phase, each stacked on the one before.

1. Name branches `phase-1-skeleton`, `phase-2-browsing` and so on. Phase 1 starts from `main`. Every later phase starts from the branch before it.
2. Finish the phase. All its "Done when" checks must pass, along with every earlier test.
3. Read your whole diff against the plan, as a reviewer would, and fix what you find.
4. Push the branch and open the pull request with `gh pr create`, using the previous phase's branch as `--base` (`main` for phase 1).
5. In the pull request, say what was built, list each "Done when" check with its real test output, and link the pull request below it. Never claim a check that you did not run.
6. Start the next phase.

- If a check still fails after three honest attempts, open the pull request as a draft, say what fails, and stop. Never build on a broken phase, and never weaken a test to make it pass.
- To fix an earlier phase, commit on its branch, then merge that branch into each later one in order. Never rebase or force-push.
- Never push to `main` or merge a pull request. Suneel does that.
- When a session starts, run `gh pr list` and `git status` to see which phase you are on, then continue from there.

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
