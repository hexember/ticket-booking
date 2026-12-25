.PHONY: db build migrate migrate-down seed run run2 test sms-test loadtest-users loadtest loadtest-check

# Load .env for one command. A shell reads it, not make.
ENV := set -a; . ./.env; set +a;

# Homebrew does not always put psql on the PATH.
PG_BIN := $(shell dirname "$$(command -v psql || echo "$$(brew --prefix postgresql@17)/bin/psql")")

# Made once from the example, then never touched again.
.env:
	cp .env.example .env

# Creates the two databases if they are missing. Changes nothing otherwise.
db:
	@redis-cli ping >/dev/null || { echo "Redis does not answer on localhost:6379"; exit 1; }
	@v=$$("$(PG_BIN)/psql" -d postgres -Atc "SHOW server_version") || exit 1; \
	case "$$v" in 17*) ;; *) echo "Postgres 17 is needed, found $$v"; exit 1;; esac
	@for d in ticket_booking_dev ticket_booking_test; do \
	  if [ "$$("$(PG_BIN)/psql" -d postgres -Atc "SELECT 1 FROM pg_database WHERE datname = '$$d'")" = 1 ]; then \
	    echo "$$d exists"; \
	  else \
	    "$(PG_BIN)/createdb" "$$d" && echo "$$d created" || exit 1; \
	  fi; \
	done

build:
	go build -o bin/server ./cmd/server

migrate: .env build
	@$(ENV) bin/server migrate up

# Rolls back every migration, which deletes all data in the dev database.
migrate-down: .env build
	@$(ENV) bin/server migrate down

seed: .env build
	@$(ENV) bin/server seed

run: .env build
	@$(ENV) exec bin/server

# A second Go server on port 8081, next to "make run".
run2: .env build
	@$(ENV) HTTP_ADDR=:8081 exec bin/server

# Sends one REAL SMS, which costs money. Only Suneel runs this.
sms-test: .env build
	@$(ENV) bin/server sms-test "$(PHONE)"

# Load test. Start "make run" in another terminal first.
USERS ?= 10000
VUS ?= 100

# Creates test users, saves their cookies for k6, and frees the seats that
# earlier load tests took. Refuses to run in production.
loadtest-users: .env build
	@$(ENV) bin/server loadtest $(USERS) loadtest/sessions.json

loadtest: loadtest-users
	@k6 run --quiet -e VUS=$(VUS) loadtest/booking.js
	@$(MAKE) -s loadtest-check

# Looks in Postgres for any seat sold twice. The sum over all bookings must
# also match the number of different seats.
loadtest-check: .env
	@$(ENV) "$(PG_BIN)/psql" "$$DATABASE_URL" -v ON_ERROR_STOP=1 -f loadtest/check.sql

# One package at a time: they share one test database and one Redis database.
test: .env
	@$(ENV) go vet ./... && go test -race -count=1 -p 1 ./...
