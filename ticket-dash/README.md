# ticket-dash: the frontend

All frontend code for the ticket booking system goes in this folder. This is the site customers use to browse events, pick seats and see their tickets.

**Read `../Plan.md` first.** It is the full plan, and it wins if anything here disagrees with it.

## What goes here

- The React app, built with Vite and TypeScript
- Pages: events, shows, seat map, my tickets
- The login dialog and the countdown
- API calls and the live seat-map connection, as browser code
- Styles, images and frontend tests

Section 4 of the plan lists the exact folders.

## What does not go here

- Go code, SQL, migrations or Redis scripts. Those go in `../ticket-apis`.
- Passwords, keys or other secrets. Everything in this folder can end up in the user's browser.

## Rules

- Run `npm` commands from this folder.
- Talk to the backend only through `/api/v1`, never to Postgres or Redis.
- In development, Vite passes `/api` requests, WebSockets included, to `http://localhost:8080`.
- The server decides who gets a seat. Never show a seat as yours until the server says yes.
- If the API is missing something, change it in `../ticket-apis`. Do not work around it here.

Build phase: 7. Leave this folder alone until phases 1 to 6 are done.
