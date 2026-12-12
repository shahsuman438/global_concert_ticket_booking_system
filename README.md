# Global Concert Ticket Booking System

A concert ticket booking app with a React + TypeScript frontend (`app/`), a Go API (`server/`), and PostgreSQL as the source of truth.
Users can see ticket tiers and availability, book 1–10 tickets in a tier, and see whether the simulated payment and booking succeeded.

The two properties the system is built around:

- **No overselling.** Concurrent bookings can never sell more tickets than exist.
- **Safe retries.** Re-sending a booking request with the same `Idempotency-Key` can never book twice.

The full specification is in [`.claude/specs/01_ticket_booking.md`](.claude/specs/01_ticket_booking.md), and the implementation plan is in [`.claude/plan/01ticket_booking_plan.md`](.claude/plan/01ticket_booking_plan.md).

| Tier              | Code        | Price |
|-------------------|-------------|-------|
| VIP               | `VIP`       | $100  |
| Front Row         | `FRONT_ROW` | $50   |
| General Admission | `GA`        | $10   |

## Contents

- [Quick start (Docker)](#quick-start-docker)
- [Local development](#local-development)
- [Tests and checks](#tests-and-checks)
- [API](#api)
- [How double-booking is prevented](#how-double-booking-is-prevented)
- [Idempotency](#idempotency)
- [Project layout](#project-layout)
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
| DB      | `postgres://concert:concert@localhost:5432/concert`  |

On startup the server applies the SQL migrations in `server/internal/database/migrations/`. These create the schema and seed one event: VIP 50, Front Row 100, GA 500 tickets. Migrations are tracked in `schema_migrations` and protected by an advisory lock, so several API instances can start at once safely.

To change ports or credentials, copy `.env.example` to `.env`. To reset all data, run `docker compose down -v`, which deletes the database volume.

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
- request hashing;
- how errors map to HTTP statuses;
- the HTTP handlers.

The **PostgreSQL integration and concurrency tests** in `internal/store/*_integration_test.go` run only when `TEST_DATABASE_URL` is set; otherwise they are skipped. They need a real database, because a mock cannot reproduce row locks. Each test creates and deletes its own event, so the tests can share a database with the seed data. A separate database is still recommended:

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

### Frontend

```sh
cd app
npm run lint
npm test        # Vitest + Testing Library
npm run build   # type-check + production build
```

The tests cover:

- tier and price rendering, and sold-out tiers;
- quantity validation;
- disabling the form while a booking is in flight;
- the confirmation, payment-declined, insufficient-inventory and network-error states;
- the idempotency-key lifecycle: a retry reuses the key, and a new attempt gets a new key.

### Manual smoke test

1. Run `docker compose up --build` and open http://localhost:3000.
2. Book 2 VIP tickets. A confirmation appears, and VIP shows 48 of 50 left.
3. Tick **Simulate payment failure (demo)** and book. "Payment declined" appears, and availability is unchanged.
4. Ask for more tickets than remain, for example via the API with curl. You get a `409` and nothing is booked.

## API

All responses are JSON. Errors always have this shape:

```json
{ "error": { "code": "INSUFFICIENT_INVENTORY", "message": "Only 1 VIP ticket remains." } }
```

### `GET /api/events`

Returns each event with its tiers, prices in integer cents, and current availability. Availability is a snapshot; the booking request makes the final check.

```sh
curl http://localhost:8080/api/events
```

### `POST /api/bookings`

```sh
curl -i http://localhost:8080/api/bookings \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: 9f1c2d1e-0000-4000-8000-000000000001' \
  -d '{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","tier":"VIP","quantity":2,"mockUserId":"demo-user","simulatePaymentFailure":false}'
```

```json
{
  "booking": {
    "id": "…", "eventId": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10", "tier": "VIP",
    "quantity": 2, "unitPriceCents": 10000, "totalPriceCents": 20000,
    "status": "confirmed", "createdAt": "2026-12-11T10:00:00Z"
  }
}
```

The server ignores any price the client sends; the total always comes from the database price. `simulatePaymentFailure` is a demo control only.

| HTTP | Code                                                  | When                                                               |
|------|-------------------------------------------------------|--------------------------------------------------------------------|
| 201  | —                                                     | Booking confirmed.                                                 |
| 400  | `INVALID_REQUEST`                                     | Malformed JSON, unknown tier, quantity not 1–10, bad `mockUserId`.  |
| 400  | `MISSING_IDEMPOTENCY_KEY` / `INVALID_IDEMPOTENCY_KEY` | Header missing, or not 1–255 printable ASCII characters.           |
| 402  | `PAYMENT_FAILED`                                      | Simulated decline. The body also contains the `payment_failed` booking. No tickets are consumed. |
| 404  | `EVENT_NOT_FOUND`                                     | Unknown event, or the event has no such tier.                      |
| 409  | `INSUFFICIENT_INVENTORY`                              | Fewer tickets left than requested. Nothing is booked.              |
| 422  | `IDEMPOTENCY_KEY_REUSED`                              | Same key (for this `mockUserId`) sent with different booking details. |
| 500  | `INTERNAL_ERROR`                                      | Unexpected error. Nothing was committed.                           |

Sending the same request again with the same key returns the **original** status and body (`201` or `402`), plus the header `Idempotent-Replayed: true`.

## How double-booking is prevented

PostgreSQL is the only authority for inventory; there are no in-memory locks or caches. Each booking runs in one transaction, implemented in [`server/internal/store/bookings.go`](server/internal/store/bookings.go):

1. Claim the idempotency key: `INSERT … ON CONFLICT DO NOTHING` on the primary key `(mock_user_id, idempotency_key)`.
2. Lock the tier's inventory row with `SELECT … FOR UPDATE`. Every other booking for that event and tier now waits until this transaction ends.
3. While holding the lock, check that `available_quantity >= quantity`. If not, roll back and return `409`. Bookings are **all-or-nothing**.
4. Simulate the payment in-process (no network call while the lock is held).
5. On success, decrement the inventory and insert a `confirmed` booking. On a decline, insert a `payment_failed` booking and leave inventory untouched.
6. Store the response on the idempotency record, then **commit**. Only after the commit does the API respond.

Because the check and the decrement happen under the same row lock, two requests can never both see the same "last ticket". Every early return rolls back the whole transaction, so inventory is never partially updated. A `CHECK (available_quantity >= 0)` constraint is a second line of defence. Each transaction locks at most one inventory row, so lock-ordering deadlocks cannot happen. The default `READ COMMITTED` isolation level is sufficient, because the lock makes each waiting transaction re-read the committed quantity.

## Idempotency

- The client sends an `Idempotency-Key` header with each booking attempt. Keys are scoped per `mockUserId`.
- The server stores a SHA-256 hash of the booking details (`eventId`, `tier`, `quantity`, `simulatePaymentFailure`) together with the final response.
  - Same key and same details: the stored response is returned, and nothing new is written.
  - Same key and different details: the server returns `422`.
- If two requests with the same key arrive at the same time, the second one's `INSERT` blocks on the primary key until the first transaction finishes. It then sees the stored response, so there is no visible "in progress" state.
- Only final outcomes are stored: `201` (confirmed) and `402` (payment failed). A `400`, `404`, `409` or `500` rolls back the key claim too, so the key can be used again.
- The frontend ([`app/src/hooks/useBooking.ts`](app/src/hooks/useBooking.ts)):
  - creates a key when the user submits;
  - reuses it **only** for a retry after a network error, timeout or `5xx`, when the outcome is unknown;
  - creates a new key after any definite answer, or when the tier, quantity or toggle changes.

  The demo `mockUserId` is stored in `localStorage`. It is not authentication.

## Project layout

```text
app/                         React + TS (Vite); nginx serves the build in Docker and proxies /api
  src/api/                   typed API client (createBooking never throws; returns an outcome)
  src/hooks/                 useEvents, useBooking (idempotency keys), useMockUserId
  src/components/            TierSelector, BookingForm, BookingResult, EventBooking
server/
  cmd/api/                   entrypoint, graceful shutdown
  internal/booking/          domain: tiers, validation, request hash, payment simulator, errors
  internal/store/            PostgreSQL access: catalog + transactional booking (+ integration tests)
  internal/httpapi/          routes, handlers, middleware
  internal/database/         pgx pool + embedded, advisory-locked migrations
docker-compose.yml           db + server + app
```

## Trade-offs

- **PostgreSQL row lock rather than a distributed lock.** It is durable and simple, and needs no extra lock service.
- **One inventory row per event and tier.** This is easy to reason about, but a very popular tier becomes a "hot row" that every booking waits on. If that becomes a bottleneck, the tier can be split into N inventory buckets and bookings spread across them.
- **All-or-nothing bookings rather than partial fulfilment.** The result is simpler for users and for the code.
- **Synchronous booking with a local payment simulation.** A real payment provider should not be called while holding a lock. The production design is: reserve inventory with an expiry, charge the card outside the transaction, then confirm or release the reservation through an idempotent state machine.
- **One write authority per event rather than active-active writes.** A distant user may see more latency, but regional copies decrementing stock independently would oversell.
- **Mock identity rather than authentication.** The identity only scopes idempotency keys for the demo; it is not a security boundary.
- **Integer cents.** They avoid floating-point rounding errors.
- **Idempotency records are kept indefinitely.** Production would expire them, for example after 24 hours; a cleanup job is out of scope.

## Scale, latency and availability (design intent)

> These are production design directions. The local implementation is not deployed this way, and these numbers have not been measured.

**About 1,000,000 daily active users and 50,000 peak concurrent users**

- Serve the static React build from a global CDN.
- Cache `GET /api/events` at the edge or in a regional cache with a short TTL. Cached quantities are only a hint; the booking request makes the real check.
- Run stateless Go API instances behind regional load balancers. Scale on request rate, CPU, and database connection pressure.
- Pool database connections (`pgxpool`, PgBouncer), set request timeouts, and use admission control so PostgreSQL never sees one connection per user.
- Partition inventory ownership by event. Serve reads from replicas and caches, separately from booking writes.
- For a very popular on-sale, put a queue or waiting room in front of booking to smooth the burst. The final decision stays transactional.

**p95 booking latency under 500 ms**

- Keep the booking transaction short: one indexed lock, one update, two inserts, and no external calls.
- Place the API near the event's write region, and minimise synchronous network hops.
- Monitor lock wait time, pool saturation and query latency, and load-test p50/p95/p99. Distant users pay network latency, because strong consistency requires reaching the event's write authority.

**99.99% availability (about 52 minutes of downtime a year)**

- Run API instances across several availability zones, with health checks (`/healthz` checks the database), rolling deploys and automatic restarts.
- Use managed PostgreSQL high availability: synchronous replication across zones, automatic failover, point-in-time recovery, and tested restore drills.
- If the database is degraded, keep serving the catalog from cache, but refuse bookings ("fail closed"). Never confirm a booking based on a cache.
- For regional disaster recovery, keep replicas with defined recovery point and recovery time objectives. Fence the old writer on failover to avoid split-brain inventory.
- For global booking, either give each event a single write region or use a globally consistent database. Regional counters with asynchronous replication can oversell.
- Four nines also depends on service-level objectives, alerting, on-call, capacity planning and failure testing, not just on application code.
