# Global Concert Ticket Booking System

A concert ticket booking app with a React + TypeScript frontend (`app/`), a Go API (`server/`), and PostgreSQL as the source of truth.
Users can browse and search events, open one, book 1–10 tickets across its tiers, and see whether the simulated payment and booking succeeded.
An [admin dashboard](#admin-dashboard) at `/admin` creates events with their own ticket categories, reports each event's sales, searches bookings by ID or email, and prints tickets.

The two properties the system is built around:

- **No overselling.** Concurrent bookings can never sell more tickets than exist.
- **Safe retries.** Re-sending a booking request with the same `Idempotency-Key` can never book twice.

[`ARCHITECTURE.md`](ARCHITECTURE.md) covers the design in depth: the decision records, C4 diagrams, ER diagram, a step-by-step account of the booking race, and how the design would meet the scale, latency and availability targets.

The specifications are [`01_ticket_booking.md`](.claude/specs/01_ticket_booking.md) and [`02_feature.md`](.claude/specs/02_feature.md), which extends it. The implementation plans are [`01ticket_booking_plan.md`](.claude/plan/01ticket_booking_plan.md) and [`02_feature.md`](.claude/plan/02_feature.md).

The seeded events have three tiers. Events created in the admin dashboard have categories the admin names and prices (spec [`05_admin_dashboard.md`](.claude/specs/05_admin_dashboard.md)).

| Tier              | Code        | Price |
|-------------------|-------------|-------|
| VIP               | `VIP`       | $100  |
| Front Row         | `FRONT_ROW` | $50   |
| General Admission | `GA`        | $10   |

## Contents

- [Quick start (Docker)](#quick-start-docker)
- [Local development](#local-development)
- [Tests and checks](#tests-and-checks)
- [Pages](#pages)
- [API](#api)
- [How double-booking is prevented](#how-double-booking-is-prevented)
- [Idempotency](#idempotency)
- [Confirmation email](#confirmation-email)
- [Admin dashboard](#admin-dashboard)
- [Project layout](#project-layout)
- [Upgrading from the first release](#upgrading-from-the-first-release)
- [Trade-offs](#trade-offs)
- [Scale, latency and availability (design intent)](#scale-latency-and-availability-design-intent)

## Quick start (Docker)

Prerequisites: Docker with Compose v2.

```sh
docker compose up --build
```

| Service | URL                                                  |
|---------|------------------------------------------------------|
| App     | http://localhost:3000                                |
| API     | http://localhost:8080/api/events                     |
| Health  | http://localhost:8080/healthz                        |
| Swagger | http://localhost:8080/swagger/index.html             |
| DB      | `postgres://concert:concert@localhost:5432/concert`  |

On startup the server applies the SQL migrations in `server/internal/database/migrations/`. These create the schema and seed 65 events: the original *Global Concert 2026* and 64 sample events dated relative to the first start, some sold out or nearly so. Each has VIP 50, Front Row 100 and GA 500 tickets. Migrations are tracked in `schema_migrations` and protected by an advisory lock, so several API instances can start at once safely.

To change ports or credentials, copy `.env.example` to `.env`. To use the admin dashboard, set `ADMIN_LOGIN_KEY` there to at least 12 characters (for `go run`, set it in `server/.env`); without it the admin API answers `404`, and the server logs why at startup. To reset all data, run `docker compose down -v`, which deletes the database volume.

## Local development

Prerequisites: Go 1.23+, Node 22.12+, and a PostgreSQL 13+ database (`docker compose up -d db` provides one).

```sh
# API on :8080. It reads server/.env; copy server/.env.example to start.
cd server
go run ./cmd/api

# Frontend on :5173. The Vite dev server proxies /api to :8080.
cd app
npm install
npm run dev
```

Server configuration (environment variables or `server/.env`):

| Variable               | Default  | Purpose                                                    |
|------------------------|----------|------------------------------------------------------------|
| `DATABASE_URL`         | required | PostgreSQL connection string                               |
| `PORT`                 | `8080`   | HTTP port                                                  |
| `RUN_MIGRATIONS`       | `true`   | Apply migrations on startup                                |
| `CORS_ALLOWED_ORIGINS` | empty    | Comma-separated origins; only needed for cross-origin calls |
| `DB_MAX_CONNS`         | `20`     | Upper bound on database connections per instance           |
| `WORKER_ENABLED`       | `true`   | Process queued tasks (confirmation emails) in this instance |
| `EMAIL_FAILURE_RATE`   | `0`      | Share of simulated sends, 0 to 1, that fail, to show retries |

## Tests and checks

### Backend

```sh
cd server
go vet ./...
go test ./...
```

Unit tests cover:

- validation and its limits;
- tier prices;
- request hashing, and compatibility with hashes of the first release;
- email validation;
- cursors, filters and cache headers;
- how errors map to HTTP statuses;
- the services, with a fake repository;
- the controllers, with a fake service, and the generic handlers;
- the dependency rules between packages.

The **PostgreSQL integration, concurrency and HTTP contract tests** (`*_integration_test.go` under `server/tests/`, and `server/tests/httpapi/contract_test.go`) run only when `TEST_DATABASE_URL` is set; otherwise they are skipped. They need a real database, because a mock cannot reproduce row locks. Each test creates and deletes its own events, so the tests can share a database with the seed data. A separate database is still recommended:

```sh
# bash
createdb -h localhost -U concert concert_test   # or: CREATE DATABASE concert_test;
TEST_DATABASE_URL="postgres://concert:concert@localhost:5432/concert_test?sslmode=disable" go test -race ./...
```

```powershell
# PowerShell
$env:TEST_DATABASE_URL = "postgres://concert:concert@localhost:5432/concert_test?sslmode=disable"
go test ./...
```

`-race` needs cgo, which means a C compiler. On Windows without gcc, leave `-race` out.

The concurrency tests:

| Test | What it proves |
|------|----------------|
| `TestConcurrentBookingsNeverOversell` | 50 simultaneous 1-ticket bookings against 10 tickets: exactly 10 succeed and 40 get `409`; stock ends at 0. |
| `TestConcurrentMixedQuantitiesConserveInventory` | 30 simultaneous bookings of 1–4 tickets: confirmed quantity + remaining stock always equals the starting stock, and it never goes negative. |
| `TestConcurrentSameKeyBooksOnce` | 20 simultaneous requests with one `Idempotency-Key`: exactly one booking and one decrement; the other 19 get the identical response, marked as replays. |
| `TestConcurrentSeveralTiersConserveInventory` | Bookings with overlapping tiers, listed in opposite orders: no deadlock, no oversell, and every tier adds up. |

### Frontend

```sh
cd app
npm run lint
npm test        # Vitest + Testing Library
npm run build   # type-check + production build
```

The tests cover:

- the booking form: quantity limits, the running total, email validation and sold-out tiers;
- the confirmation, payment-declined, insufficient-inventory and network-error states;
- the idempotency-key lifecycle, including a retry after leaving the page;
- routing, "page not found" and load errors;
- lazy loading, search, and returning to the list.

### Load checks

[`server/cmd/loadtest`](server/cmd/loadtest/main.go) measures latency at 50 concurrent requests and checks for overselling across instances. **It books tickets**, so use a throwaway database; it refuses to run without the test data.

```sh
# bash, from server/
createdb -h localhost -U concert concert_load
export LOAD_DATABASE_URL="postgres://concert:concert@localhost:5432/concert_load?sslmode=disable"
DATABASE_URL="$LOAD_DATABASE_URL" PORT=8101 go run ./cmd/api &   # applies the migrations
DATABASE_URL="$LOAD_DATABASE_URL" PORT=8102 go run ./cmd/api &
# once both are listening:
psql "$LOAD_DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/seed_load.sql
go run ./cmd/loadtest -urls http://localhost:8101,http://localhost:8102
```

Results on 12 December 2026 with 10,001 extra events, two API instances and 2,000 requests per scenario. The load tool, both instances and PostgreSQL 16 all ran on one Windows laptop, so read these as a guard against regressions, not as production capacity.

| Scenario | p95 | Limit |
|----------|-----|-------|
| Event list, first page | 131 ms | 200 ms |
| Event list, deeper pages | 36 ms | 200 ms |
| Name search | 135 ms | 200 ms |
| Event detail | 6 ms | 200 ms |
| Booking, spread over events | 46 ms | 500 ms |
| Booking, all on one event | 166 ms | 500 ms |

The oversell check asked for far more seats than one event had: every tier added up, nothing went negative and there were no deadlocks. `EXPLAIN` showed index use for the list, a deep cursor page, name search and event detail.

### Manual smoke test

1. Run `docker compose up --build` and open http://localhost:3000.
2. Scroll down until "You have reached the end of the list.", then search for `copper sky`.
3. Open an event and book 5 VIP and 3 Front Row. The confirmation shows $650 and your email, and availability drops.
4. Tick **Simulate payment failure (demo)** and book. "Payment declined" appears, and availability is unchanged.
5. Go back. The search, the loaded events and the scroll position are as you left them.
6. Open http://localhost:3000/abc. "Page not found" appears.
7. Run `docker compose stop db` with a booking page open and book. Nothing is shown as confirmed. Run `docker compose start db` and use the **Retry** button under the booking form.

## Pages

| Path | Page |
|------|------|
| `/` (`?q=&date=`) | Event list and search. More events load as you scroll. |
| `/events/:eventId` | Booking page |
| `/admin` | Admin sign-in, then all events with sales figures |
| `/admin/events/new` | Create an event and its ticket categories |
| `/admin/events/:eventId` | One event's figures per category, and its bookings |
| `/admin/bookings` | Bookings across all events, searchable by booking ID or email |
| `/admin/bookings/:bookingId/print` | Printable tickets, one per admission |
| `/404` and anything else | Page not found. This is decided in the browser; nginx answers `200`. |

## API

Swagger UI for every endpoint is at http://localhost:8080/swagger/index.html (on the API port, not the web app's). It is generated by [swaggo](https://github.com/swaggo/swag) from the comments above each handler into `server/docs/`. After changing those comments or a request or response type, regenerate it and commit the result:

```sh
# from server/
go generate ./cmd/api
```

All responses are JSON. Errors always have this shape:

```json
{ "error": { "code": "INSUFFICIENT_INVENTORY", "message": "Only 1 VIP ticket remains." } }
```

### `GET /api/events`

Upcoming events, soonest first.

| Parameter | Meaning |
|-----------|---------|
| `limit` | Page size, 1–50, default 20 |
| `cursor` | `nextCursor` of the previous page. It belongs to one set of filters. |
| `q` | Case-insensitive part of the event name, up to 100 characters |
| `startsFrom`, `startsBefore` | RFC 3339 instants: inclusive and exclusive bounds on the start time |

```sh
curl "http://localhost:8080/api/events?limit=1&q=copper"
```

```json
{
  "events": [{
    "id": "…", "name": "Copper Sky Tour 1", "venue": "…", "startsAt": "…",
    "minPriceCents": 1000, "availability": "available",
    "tiers": ["…"]
  }],
  "nextCursor": "opaque string, or null on the last page"
}
```

`availability` is `available`, `few_left` (10% or less of all seats remain) or `sold_out`. `tiers` is there for clients of the first release.

### `GET /api/events/{id}`

Returns `{ "event": … }` with the tiers, prices in integer cents and current quantities. Past events are returned too. An unknown or malformed ID is `404 EVENT_NOT_FOUND`.

Availability in both responses is a snapshot; the booking request makes the final check.

| Endpoint | `Cache-Control` |
|----------|-----------------|
| List | `public, max-age=15, stale-while-revalidate=30, stale-if-error=300` |
| Detail | `public, max-age=0, s-maxage=2` |
| Errors | `no-store` |

Both reads have a 2 s database deadline.

### `POST /api/bookings`

```sh
curl -i http://localhost:8080/api/bookings \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: 9f1c2d1e-0000-4000-8000-000000000001' \
  -d '{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","items":[{"tier":"VIP","quantity":5},{"tier":"FRONT_ROW","quantity":3}],"mockUserId":"demo-user","email":"fan@example.com","simulatePaymentFailure":false}'
```

```json
{
  "booking": {
    "id": "…", "eventId": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10",
    "items": [
      { "tier": "VIP", "quantity": 5, "unitPriceCents": 10000, "lineTotalCents": 50000 },
      { "tier": "FRONT_ROW", "quantity": 3, "unitPriceCents": 5000, "lineTotalCents": 15000 }
    ],
    "totalPriceCents": 65000, "status": "confirmed", "createdAt": "…"
  }
}
```

- `items` holds 1–10 distinct tiers (ticket categories) of the event, each at least 1, at most 10 tickets in total. A code the event does not sell is `404 EVENT_NOT_FOUND`.
- `email` is one plain address. It is stored with the booking, never logged and not echoed back. A confirmed booking queues a [confirmation email](#confirmation-email).
- The server ignores any price the client sends; totals always come from the database. `simulatePaymentFailure` is a demo control only.
- For clients of the first release, `tier` and `quantity` are still accepted in place of `items`, and `email` may be left out. **Only the new web app enforces the email until that support is removed.**

| HTTP | Code | When |
|------|------|------|
| 201 | — | Booking confirmed. |
| 400 | `INVALID_REQUEST` | Malformed JSON, or bad items, email or `mockUserId`. Sending both `tier` and `items`. |
| 400 | `MISSING_IDEMPOTENCY_KEY` / `INVALID_IDEMPOTENCY_KEY` | Header missing, or not 1–255 printable ASCII characters. |
| 402 | `PAYMENT_FAILED` | Simulated decline. The body also contains the `payment_failed` booking. No tickets are consumed. |
| 404 | `EVENT_NOT_FOUND` | Unknown event, or the event has no such tier. |
| 409 | `INSUFFICIENT_INVENTORY` | A tier has too few tickets. `error.details` lists every short tier. Nothing is booked. |
| 409 | `EVENT_CLOSED` | The event has started. |
| 422 | `IDEMPOTENCY_KEY_REUSED` | Same key (for this `mockUserId`) sent with different booking details. |
| 500 | `INTERNAL_ERROR` | Unexpected error. The client cannot tell whether it committed, so retry with the same key. |
| 503 | `SERVICE_BUSY` | Waited more than 3 s for a lock. Nothing is booked; retry with the same key (`Retry-After`). |

Sending the same request again with the same key returns the **original** status and body (`201` or `402`), plus the header `Idempotent-Replayed: true`.

## How double-booking is prevented

PostgreSQL is the only authority for inventory; there are no in-memory locks or caches. Each booking runs in one transaction, implemented in [`server/internal/booking/service.go`](server/internal/booking/service.go), with its SQL in [`repository.go`](server/internal/booking/repository.go):

1. Claim the idempotency key: `INSERT … ON CONFLICT DO NOTHING` on the primary key `(mock_user_id, idempotency_key)`.
2. Lock the inventory rows of all requested tiers with one `SELECT … ORDER BY tier FOR UPDATE`. Other bookings for those tiers wait until this transaction ends, for at most 3 s.
3. While holding the locks, check every tier. If any is short, roll back and return `409`. Bookings are **all-or-nothing** across tiers.
4. Simulate the payment in-process (no network call while the lock is held).
5. On success, decrement the inventory and insert a `confirmed` booking. On a decline, insert a `payment_failed` booking and leave inventory untouched.
6. Store the response on the idempotency record, then **commit**. Only after the commit does the API respond.

The comments on `LockInventory` in `repository.go` walk through the race step by step. [ARCHITECTURE.md §6](ARCHITECTURE.md#6-preventing-double-booking) shows both races as sequence diagrams: two buyers and one ticket, and one buyer sending twice.

Because the checks and decrements happen under the same row locks, two requests can never both see the same "last ticket". Every early return rolls back the whole transaction, so inventory is never partially updated. A `CHECK (available_quantity >= 0)` constraint is a second line of defence. Every transaction locks tiers in the same order, so two bookings cannot deadlock each other. The default `READ COMMITTED` isolation level is sufficient, because the lock makes each waiting transaction re-read the committed quantity.

## Idempotency

- The client sends an `Idempotency-Key` header with each booking attempt. Keys are scoped per `mockUserId`.
- The server stores a SHA-256 hash of the booking details (`eventId`, the tiers and quantities in any order, `simulatePaymentFailure` and the email) together with the final response.
  - Same key and same details: the stored response is returned, and nothing new is written.
  - Same key and different details: the server returns `422`.
- If two requests with the same key arrive at the same time, the second one's `INSERT` blocks on the primary key until the first transaction finishes. It then sees the stored response, so there is no visible "in progress" state.
- Only final outcomes are stored: `201` (confirmed) and `402` (payment failed). A `400`, `404`, `409` or `500` rolls back the key claim too, so the key can be used again.
- The frontend ([`app/src/hooks/useBooking.ts`](app/src/hooks/useBooking.ts)):
  - creates a key when the user submits;
  - reuses it **only** for a retry after a network error, timeout or `5xx`, when the outcome is unknown;
  - creates a new key after any definite answer, or when the quantities, email or toggle change;
  - keeps an unresolved attempt in `sessionStorage`, so leaving the page and coming back offers a retry with the same key.

  The demo `mockUserId` is stored in `localStorage`. It is not authentication.

## Confirmation email

A confirmed booking with an email gets a ticket by email. **The send is simulated:** nothing leaves the server, and the ticket text appears in the server log without the address (`docker compose logs server`).

- The booking transaction adds a row to `task_queue`, so a committed booking cannot lose its email, and a declined, replayed or rolled-back request adds none. The response does not wait for the send.
- One goroutine per API instance (`startProcessingTask`) takes due tasks one at a time, chooses the handler from `metadata.task` and runs it with a 10 s timeout. `FOR UPDATE SKIP LOCKED` keeps instances off each other's tasks.
- A task gets 3 attempts, waiting about 100 s and then 200 s (exponential backoff with jitter). Errors that cannot be fixed by retrying fail at once.
- A task is leased for 60 s. If the process dies while running it, it is picked up again when the lease expires.
- Delivery is **at least once**: a crash just after sending repeats the email. The task ID is passed to the sender as a deduplication key.

To see retries, set `EMAIL_FAILURE_RATE=1`. To find and rerun failed tasks:

```sql
SELECT id, metadata, attempts, last_error FROM task_queue WHERE status = 'failed';
UPDATE task_queue SET status = 'queued', attempts = 0, run_at = now(), updated_at = now() WHERE id = '…';
```

## Admin dashboard

Open http://localhost:3000/admin (or :5173 in development) and sign in with the login key from `ADMIN_LOGIN_KEY`. The key is kept in `sessionStorage`, so it never outlives the browser session. A tab opened from the dashboard, such as the print view, gets the key from an open admin tab over a `BroadcastChannel` instead of asking again. Signing out, or any `401`, signs out every admin tab. The admin pages are a separate code chunk that customers never download.

| Endpoint | Purpose |
|----------|---------|
| `GET /api/admin/events?limit=&cursor=&q=` | All events, latest first, past ones included, with capacity, sold, bookings and revenue |
| `GET /api/admin/events/{id}` | One event with figures per category |
| `POST /api/admin/events` | Create an event and its categories |
| `POST /api/admin/bookings/search` | List and search bookings, newest first |
| `GET /api/admin/bookings/{id}` | One booking with its event, for printing |

Every admin request needs `Authorization: Bearer <ADMIN_LOGIN_KEY>` (`401 UNAUTHORIZED` otherwise), and every admin response is `Cache-Control: no-store`.

```sh
curl -i http://localhost:8080/api/admin/events \
  -H "Authorization: Bearer $ADMIN_LOGIN_KEY" -H 'Content-Type: application/json' \
  -d '{"id":"0b8d9c44-2f61-4c3e-a7a5-8f1d2e3c4b5a","name":"Aurora Nights","venue":"Madison Square Garden","startsAtLocal":"2027-03-14T20:00","timeZone":"America/New_York","categories":[{"name":"VIP Lounge","quantity":200,"priceCents":15000},{"name":"Balcony","quantity":1500,"priceCents":4500}]}'
```

- **Creating an event.** The client generates `id` once per form: sending the same event again returns `200` with the stored event, and different details with that ID are `409 EVENT_EXISTS`. `startsAtLocal` is the wall-clock time at the venue in `timeZone`; a time skipped by a daylight-saving change is rejected and a repeated one takes the earlier instant. 1–10 categories, names unique ignoring case, 1–100,000 tickets, $0.01–$10,000.00. Each category's code comes from its name (`VIP Lounge` → `VIP_LOUNGE`) and is what bookings send as `tier`. The form takes dollars and converts them to cents as text, never through floating point.
- **Searching bookings.** `{"eventId","query","status","limit","cursor"}`, all optional. `query` matches a whole booking ID, the start of one (4 or more hex digits, a range on the primary key) or part of an email (3 or more characters, a trigram index), ignoring case. It is a `POST` so that an email never appears in a URL or access log; the web app keeps the search out of the URL and storage too. Paging is by keyset cursor, with Next and Previous.
- **Printed tickets.** One ticket per admission: 5 VIP + 3 Balcony prints 8. Each is 5.5 × 2 in with a 1.5 in tear-off stub, four to a Letter or A4 page, black on white so greyscale and "no backgrounds" print the same. It shows the event, venue, date and time in the venue's time zone, category, price, "Ticket 3 of 8", a ticket number (first 8 characters of the booking ID and the admission number, e.g. `4B7F6C1E-03`) and the full booking ID. It has no email and no QR code. Only confirmed bookings print, and a reprint is identical.

## Project layout

```text
app/                         React + TS (Vite); nginx serves the build in Docker and proxies /api
  src/api/                   typed API client (createBooking never throws; returns an outcome)
  src/router/                small History API router
  src/pages/                 home, booking and not-found pages
  src/hooks/                 event list, one event, booking (idempotency keys), mock user ID
  src/components/            search, event list, booking form and result
  src/admin/                 admin dashboard (lazy chunk): client, pages, tickets and print styles
  tests/                     all frontend tests; support/ holds the fake API and setup
server/
  cmd/api/                   entrypoint, graceful shutdown
  cmd/loadtest/              load and oversell checks
  docs/                      generated Swagger description; do not edit
  scripts/                   load-test data
  internal/booking/          bookings: controller, service, repository, data, validation, payment
  internal/event/            event catalog and its administration: controller, service, repository, data, validation
  internal/tasks/            task queue and the worker that processes it
  internal/notification/     confirmation email and the simulated sender
  internal/common/           domain errors, response writers, route registration, generic Create/Get/GetBy handlers
  internal/tier/             ticket tiers
  internal/httpapi/          router, health check, middleware
  internal/stats/            percentiles for the load checks
  internal/database/         pgx pool + embedded, advisory-locked migrations
  tests/                     all Go tests, one folder per package; testdb/ holds the database fixtures
docker-compose.yml           db + server + app
```

## Upgrading from the first release

1. Deploy the API first. It applies the migrations, which backfill `booking_items` for existing bookings, and still serves the old web app.
2. Deploy the web app.
3. Once no old instances or clients remain (a later release): re-run the backfill, drop `bookings.tier`, `quantity` and `unit_price_cents`, remove the old request, response and list fields, and make `email` required.

Between steps 1 and 2 the old web app re-reads the now cacheable list after a booking, so it can show availability from before the booking for up to about 45 s. Bookings are still checked against the database.

## Trade-offs

- **PostgreSQL row lock rather than a distributed lock.** It is durable and simple, and needs no extra lock service.
- **One inventory row per event and tier.** This is easy to reason about, but a very popular tier becomes a "hot row" that every booking waits on. If that becomes a bottleneck, the tier can be split into N inventory buckets and bookings spread across them.
- **The event list may be slightly stale.** It is cached briefly, and the web app keeps loaded events while you visit a booking page. The booking page always reads fresh numbers.
- **A hand-written router and data hooks rather than libraries**, to avoid new dependencies for three routes and two reads.
- **All-or-nothing bookings rather than partial fulfilment.** The result is simpler for users and for the code.
- **Synchronous booking with a local payment simulation.** A real payment provider should not be called while holding a lock. The production design is: reserve inventory with an expiry, charge the card outside the transaction, then confirm or release the reservation through an idempotent state machine.
- **One write authority per event rather than active-active writes.** A distant user may see more latency, but regional copies decrementing stock independently would oversell.
- **A queue in PostgreSQL rather than a message broker.** The task commits with the booking, with nothing extra to run. Polling every second and one task at a time are enough for email; a slow send delays the ones behind it. Finished tasks are kept, and there is no cleanup job.
- **One shared admin login key rather than admin accounts.** It is simple to run, but there is no per-person audit and changing it signs everyone out. Use a long random key outside local development. Accounts and roles would come with a real identity provider.
- **Emails in admin responses.** The admin needs them to find a customer's booking, so admin responses carry them, uncached; they still never reach a URL, a log or an error message.
- **Printing from the browser rather than generating PDFs.** HTML and print CSS need no new dependency, and "Save as PDF" covers the PDF case. A QR code is left out until something scans tickets.
- **Mock identity rather than authentication.** The identity only scopes idempotency keys for the demo; it is not a security boundary.
- **Integer cents.** They avoid floating-point rounding errors.
- **Idempotency records are kept indefinitely.** Production would expire them, for example after 24 hours; a cleanup job is out of scope.

## Scale, latency and availability (design intent)

> These are production design directions. The local implementation is not deployed this way, and these production numbers have not been measured; see [Load checks](#load-checks) for local figures.

**About 1,000,000 daily active users and 50,000 peak concurrent users**

- Serve the static React build from a global CDN.
- Cache the catalog reads at the edge or in a regional cache; the API already sends `Cache-Control` headers for it. Cached quantities are only a hint; the booking request makes the real check.
- Run stateless Go API instances behind regional load balancers. Scale on request rate, CPU, and database connection pressure.
- Pool database connections (`pgxpool`, PgBouncer), set request timeouts, and use admission control so PostgreSQL never sees one connection per user.
- Partition inventory ownership by event. Serve reads from replicas and caches, separately from booking writes.
- For a very popular on-sale, put a queue or waiting room in front of booking to smooth the burst. The final decision stays transactional.

**p95 booking latency under 500 ms**

- Keep the booking transaction short: one indexed lock query, a few single-row writes, and no external calls.
- Place the API near the event's write region, and minimise synchronous network hops.
- Monitor lock wait time, pool saturation and query latency, and load-test p50/p95/p99. Distant users pay network latency, because strong consistency requires reaching the event's write authority.

**99.99% availability (about 52 minutes of downtime a year)**

- Run API instances across several availability zones, with health checks (`/healthz` checks the database), rolling deploys and automatic restarts.
- Use managed PostgreSQL high availability: synchronous replication across zones, automatic failover, point-in-time recovery, and tested restore drills.
- If the database is degraded, keep serving the catalog from cache, but refuse bookings ("fail closed"). Never confirm a booking based on a cache.
- For regional disaster recovery, keep replicas with defined recovery point and recovery time objectives. Fence the old writer on failover to avoid split-brain inventory.
- For global booking, either give each event a single write region or use a globally consistent database. Regional counters with asynchronous replication can oversell.
- Four nines also depends on service-level objectives, alerting, on-call, capacity planning and failure testing, not just on application code.
