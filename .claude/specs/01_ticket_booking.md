# Concert Ticket Booking System — Specification & Implementation Plan

## 1. Goal and scope

Build a working concert ticket booking application with a React + TypeScript frontend, a Go backend, and PostgreSQL as the transactional source of truth. Users can inspect ticket tiers and availability, book one or more tickets, and see whether the simulated payment and booking succeeded.

The implementation should demonstrate race-safe inventory handling and idempotent booking requests. High availability, global scale, and performance targets are design goals to explain in the README, not infrastructure requirements for this take-home.

### In scope

- Ticket tiers with fixed USD prices:
  - VIP: $100
  - Front Row: $50
  - General Admission (GA): $10
- Read available inventory and quantities by tier.
- Book one or more tickets from a single tier per booking.
- Simulate payment success or failure without a real payment provider.
- Prevent overselling under concurrent requests.
- Make retried booking requests safe with an idempotency key.
- Document local setup, architecture, key trade-offs, testing, and scale/reliability design.

### Out of scope

- Real user accounts, authentication, and authorization.
- Real payment processing, refunds, and chargebacks.
- Seat maps, assigned seating, multiple currencies, and event administration UI.
- Production multi-region deployment and automated failover.

## 2. Proposed architecture

```text
React + TypeScript SPA
        |
        | HTTPS / JSON (plain HTTP locally)
        v
Go HTTP API (stateless)
        |
        | SQL transactions
        v
PostgreSQL (inventory, bookings, idempotency)
```

- **Frontend:** React + TypeScript (Vite), with a small API client and typed request/response models. In development, use the Vite dev-server proxy for `/api` (or explicit CORS configuration on the API).
- **Backend:** Go HTTP service with clear handler, domain/service, and persistence boundaries. Keep the implementation small; prefer the standard library (`net/http` routing) plus a PostgreSQL driver such as `pgx`.
- **Database:** PostgreSQL. SQL migrations create the event, inventory, booking, and idempotency data.
- **Local development:** Docker Compose to start PostgreSQL (and optionally the API and frontend). Configuration via environment variables (e.g. `DATABASE_URL`, `PORT`).
- **Deployment boundary:** Serve the static frontend through a CDN in production and expose the API behind a load balancer. The API instances remain stateless.

## 3. Data model

Use integer cents for money; never use floating-point values for prices or totals.

Tier codes are a fixed enum used in the API and database:

| Code        | Display name       | Price (cents) |
|-------------|--------------------|---------------|
| `VIP`       | VIP                | 10000         |
| `FRONT_ROW` | Front Row          | 5000          |
| `GA`        | General Admission  | 1000          |

### `events`

- `id` — UUID primary key.
- `name`, `venue`, `starts_at` (`timestamptz`) — display information.

### `ticket_inventory`

- `event_id` (FK → `events.id`), `tier` — composite primary key.
- `tier` — `CHECK (tier IN ('VIP', 'FRONT_ROW', 'GA'))`.
- `price_cents` — seeded from the fixed tier prices; `CHECK (price_cents > 0)`.
- `total_quantity` — initial quantity; `CHECK (total_quantity >= 0)`.
- `available_quantity` — quantity remaining; `CHECK (available_quantity >= 0 AND available_quantity <= total_quantity)`.

### `bookings`

- `id` — UUID primary key.
- `event_id`, `tier` — FK → `ticket_inventory(event_id, tier)`.
- `quantity` (`CHECK (quantity > 0)`), `unit_price_cents`, `total_price_cents`.
- `status` — `confirmed` or `payment_failed` (`CHECK` constraint).
- `mock_user_id` — a stable client-provided or locally generated mock identity; not an authentication mechanism.
- `created_at` (`timestamptz`, default `now()`).

### `idempotency_records`

- `mock_user_id`, `idempotency_key` — composite primary key (unique together).
- `request_hash` — SHA-256 of the normalized request (`eventId`, `tier`, `quantity`, `simulatePaymentFailure`); distinguishes a legitimate retry from reuse of a key for different booking details.
- `booking_id` (FK → `bookings.id`), `response_status` (HTTP status), `response_body` (`jsonb`).
- `created_at`.

Records are retained for a bounded window (e.g. 24 hours) in production; an expiry/cleanup job is out of scope for the take-home. Add indexes for event inventory lookups and any non-PK lookup paths.

## 4. API contract

All responses use JSON. Errors use a consistent body with a stable machine-readable code and a user-readable message:

```json
{ "error": { "code": "INSUFFICIENT_INVENTORY", "message": "Only 1 VIP ticket remains." } }
```

### `GET /api/events`

Returns the available event(s) and their tier inventory:

```json
{
  "events": [{
    "id": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10",
    "name": "Example Concert",
    "venue": "Example Venue",
    "startsAt": "2026-12-31T20:00:00Z",
    "tiers": [
      { "tier": "VIP",       "displayName": "VIP",               "priceCents": 10000, "totalQuantity": 50,  "availableQuantity": 12 },
      { "tier": "FRONT_ROW", "displayName": "Front Row",         "priceCents": 5000,  "totalQuantity": 100, "availableQuantity": 40 },
      { "tier": "GA",        "displayName": "General Admission", "priceCents": 1000,  "totalQuantity": 500, "availableQuantity": 321 }
    ]
  }]
}
```

Availability is informational and can become stale immediately; a successful read does not guarantee a later booking will succeed.

### `POST /api/bookings`

Request headers:

- `Idempotency-Key` (required): 1–255 printable ASCII characters (a UUIDv4 is recommended). Unique per logical booking attempt and reused unchanged for retries of that attempt.

Request body:

```json
{
  "eventId": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10",
  "tier": "VIP",
  "quantity": 2,
  "mockUserId": "demo-user",
  "simulatePaymentFailure": false
}
```

`simulatePaymentFailure` is a demo/testing control only; a production deployment would disable or ignore it.

Successful response (`201 Created`):

```json
{
  "booking": {
    "id": "b1c2...",
    "eventId": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10",
    "tier": "VIP",
    "quantity": 2,
    "unitPriceCents": 10000,
    "totalPriceCents": 20000,
    "status": "confirmed",
    "createdAt": "2026-12-11T10:00:00Z"
  }
}
```

Status codes and error codes:

| HTTP | Code                       | When                                                                  |
|------|----------------------------|-----------------------------------------------------------------------|
| 201  | —                          | New confirmed booking.                                                |
| 400  | `INVALID_REQUEST`          | Malformed JSON, unknown tier code, quantity out of range, bad user id. |
| 400  | `MISSING_IDEMPOTENCY_KEY` / `INVALID_IDEMPOTENCY_KEY` | Header missing or malformed.              |
| 402  | `PAYMENT_FAILED`           | Simulated payment decline; no inventory consumed.                     |
| 404  | `EVENT_NOT_FOUND`          | Unknown event, or the event has no inventory for that tier.           |
| 409  | `INSUFFICIENT_INVENTORY`   | Fewer tickets available than requested.                               |
| 422  | `IDEMPOTENCY_KEY_REUSED`   | Same key (for this `mockUserId`) used with a different payload.       |
| 500  | `INTERNAL_ERROR`           | Unexpected/database error; nothing is committed.                      |

**Idempotent replay:** a request whose `(mockUserId, Idempotency-Key)` matches a stored record with the same request hash returns the **original stored status code and body** (201 for a confirmed booking, 402 for a payment failure), plus the response header `Idempotent-Replayed: true`. It never creates another booking or decrements inventory again.

Server-side validation: `quantity` is an integer from 1 to 10 per booking; `tier` is one of the enum codes; `eventId` is a valid UUID that exists; `mockUserId` is non-empty and at most 64 characters; the idempotency key is present and well-formed. Never trust a client-supplied price — any price field in the request is ignored.

## 5. Concurrency and booking correctness

The database, not the UI or an in-memory Go mutex, is the authority for inventory. Every booking uses one PostgreSQL transaction (default `READ COMMITTED` isolation is sufficient with row locking):

1. Validate and normalize the request (outside the transaction); calculate the request hash.
2. Begin the transaction. Claim the key with `INSERT INTO idempotency_records ... ON CONFLICT (mock_user_id, idempotency_key) DO NOTHING`. If no row was inserted, `SELECT` the existing record: same hash → roll back and return the stored response (replay); different hash → roll back and return `422 IDEMPOTENCY_KEY_REUSED`. A concurrent request with the same key blocks on the unique index until the first transaction commits or rolls back, so no separate "in progress" state is needed.
3. Lock the matching `ticket_inventory` row with `SELECT ... FOR UPDATE` (missing row → roll back, `404`).
4. Re-check that `available_quantity >= quantity` while holding the lock. If not, roll back (releasing the key claim) and return `409 INSUFFICIENT_INVENTORY`. Bookings are **all-or-nothing**; there is no partial fulfillment.
5. Simulate payment locally (no network call). If it fails, insert a `bookings` row with `status = payment_failed`, do **not** decrement inventory, and store the `402` response in the idempotency record.
6. If it succeeds, decrement `available_quantity`, insert the `confirmed` booking using the server-side price, and store the `201` response in the idempotency record.
7. Commit before returning the response. If the commit fails, return `500` — never a success-shaped body.

Only terminal booking outcomes (`confirmed`, `payment_failed`) are persisted for idempotency. Validation errors, `404`, `409`, and `500` roll back the entire transaction, including the key claim, so the client may retry with the same key.

Concurrent requests for the same event and tier serialize on the inventory row. The second request sees the committed remaining quantity and either books the full requested quantity or receives `409 INSUFFICIENT_INVENTORY`. Each transaction locks at most one inventory row, so lock-ordering deadlocks cannot occur. Keep the transaction short: never call an external service while holding a database lock.

An equivalent alternative to steps 3–4/6 is a single conditional update: `UPDATE ticket_inventory SET available_quantity = available_quantity - $q WHERE event_id = $e AND tier = $t AND available_quantity >= $q RETURNING ...` (zero rows → insufficient inventory). Either approach is acceptable; the explicit lock is chosen here for clarity.

Ensure every error path rolls back (e.g. `defer tx.Rollback()` after `Begin`). Add brief comments at the transaction and row-lock code to make the correctness guarantee explicit.

## 6. Frontend behavior

Create a simple, responsive booking screen that:

- Loads event details, tier names, prices, and current available quantities.
- Shows a quantity input per tier (bounded 1–10 and by displayed availability), with clear sold-out/insufficient-stock states.
- Calculates an estimated total in USD for the selected tier and quantity (formatted from cents).
- Offers a clearly labeled demo "simulate payment failure" toggle.
- Disables duplicate submissions while a request is in flight.
- Manages idempotency keys per logical attempt: generate a key (`crypto.randomUUID()`) when the user submits; reuse the same key only when automatically or manually retrying after a network error, timeout, or `5xx`; generate a new key after any definitive response (`201`, `402`, `4xx`) or when the user changes the tier/quantity/toggle.
- Shows confirmed booking details or actionable validation, inventory, network, and simulated-payment errors.
- Refreshes availability after every booking attempt and provides loading, empty, and retry states for the catalog.
- Persists a generated `mockUserId` (e.g. in `localStorage`) so retries across reloads share the same idempotency scope.

Do not treat the displayed availability or client-side validation as a correctness boundary; the API makes the final decision.

## 7. Implementation phases

### Phase 1 — Repository and project setup

- Inspect existing files and preserve established tooling and conventions.
- Scaffold the frontend (Vite React + TS) and Go backend entry points.
- Add environment-based database configuration, Docker Compose for PostgreSQL, and local run instructions.
- Add PostgreSQL migrations and seed one sample event with all three tiers.

**Exit check:** frontend, API, and database start locally using documented commands.

### Phase 2 — Backend contract and persistence

- Define typed domain models, validation, error responses, and the two API routes.
- Implement database access and migrations.
- Implement inventory reads and the transactional, row-locked booking flow.
- Add idempotency-key persistence and replay behavior.
- Add the deterministic `simulatePaymentFailure` control for demo/testing.

**Exit check:** API integration tests cover catalog output, valid booking, invalid input, payment failure, insufficient inventory, idempotent replay (both 201 and 402 replays), and key reuse with a different payload (422).

### Phase 3 — Frontend booking flow

- Build the catalog/tier view and quantity selection.
- Connect the UI to the API with typed models and clear request/error states.
- Add booking confirmation, simulated failure behavior, idempotency-key lifecycle, and post-attempt availability refresh.
- Verify responsive layout and keyboard-accessible form controls.

**Exit check:** a user can complete a successful booking and understand failed attempts in the browser.

### Phase 4 — Concurrency, reliability, and documentation

- Add a concurrency test that issues more booking requests than available tickets and proves confirmed quantities never exceed seeded inventory.
- Run backend tests (`go test ./...`, ideally with `-race`), `go vet`, frontend type-check/lint/build.
- Document run steps, API behavior, race-safety, idempotency, trade-offs, and production scaling/reliability design in the top-level README.
- Verify a clean local setup from the documented instructions.

**Exit check:** all confirmed bookings fit inventory, retries do not duplicate bookings, and README instructions match the implementation.

## 8. Testing plan

Prioritize observable correctness over broad but shallow coverage:

- **Backend unit tests:** validation, tier prices, totals, request hashing, and error-code → HTTP status mapping.
- **Backend integration tests with PostgreSQL:** migrations, inventory reads, transaction rollback, payment failure, and idempotency.
- **Concurrency test:** initialize a known inventory (for example 10), launch many simultaneous requests with distinct keys, and assert confirmed booking quantities sum to exactly `10 - final available_quantity`, never exceed 10, and final inventory is non-negative.
- **Idempotency tests:** replay an identical request/key and verify it returns the same status and booking without a second decrement; fire the same key concurrently and verify exactly one booking is created; reuse the key with a changed request and verify `422` with no inventory change.
- **Frontend tests (if time permits):** tier/price rendering, invalid quantity, pending state, success, and API error presentation.
- **Manual smoke test:** follow README steps, book successfully, simulate a decline, and verify quantities update.

Use a real PostgreSQL instance (Docker Compose or testcontainers) for concurrency/integration verification; an in-memory mock cannot demonstrate database locking semantics.

## 9. Trade-offs and decisions to explain

- **PostgreSQL row locking vs. distributed lock:** row-level transactions provide a simple, durable correctness boundary without introducing a separate lock service.
- **Single inventory row per event/tier:** easy to reason about and appropriate for the assignment; a very high-demand tier can become a hot row. Mitigation if needed: split a tier into N inventory buckets and allocate across them.
- **All-or-nothing bookings:** simpler semantics for users and code than partial fulfillment.
- **Synchronous booking vs. reservation/checkout workflow:** a short, local simulated payment keeps the demo simple. A real external payment flow should reserve inventory with an expiry, call the provider outside the database transaction, and confirm or release the reservation using an idempotent state machine.
- **One write authority vs. active-active writes:** a single authoritative writer for each event/tier avoids conflicting global inventory updates. It may add latency for distant users, but is safer than independently decrementing regional copies.
- **Mock identity vs. authentication:** the identity is only needed to scope demo idempotency and is not a security boundary.
- **Integer currency values:** cents avoid floating-point rounding errors and are easy to extend to explicit currency metadata later.

## 10. Scale, latency, and availability design intent

These are production design directions for the README, not claims that the take-home implements or meets the targets.

### Approximately 1,000,000 DAU and 50,000 peak concurrent users

- Serve the static React build from a global CDN and cache event/catalog reads at the edge or in a regional cache with short TTLs. Treat cached quantities as advisory.
- Run stateless Go API instances behind regional load balancers; scale horizontally based on request rate, CPU, and database connection pressure.
- Use connection pooling (e.g. `pgxpool`, PgBouncer) and bounded request timeouts. Protect PostgreSQL with admission control and avoid opening one connection per concurrent user.
- Partition inventory ownership by event (or event/tier) so each hot inventory row has one clear write authority. Serve read traffic from replicas/caches separately from booking writes.
- For a particularly hot sale, use a queue or controlled admission/waiting room to smooth bursts, while keeping the final inventory decision transactional.

### p95 booking request below 500 ms

- Keep the API and authoritative database close to the event's write region; minimize synchronous network hops and keep booking transactions short.
- Avoid external payment calls in the transaction. Index idempotency keys and inventory lookups; monitor lock wait time, pool saturation, and database query latency.
- Measure end-to-end and server-side p50/p95/p99 latency under representative load. The target depends on geography and infrastructure and cannot be guaranteed by this local implementation.
- Route users to the appropriate event write region. A globally distant user may incur network latency; edge/API proximity helps, but strong consistency still requires reaching the event's authority.

### 99.99% availability and globally distributed users

- Deploy multiple API instances across availability zones, with health checks, rolling deployments, and automated restart/failover.
- Use a managed PostgreSQL HA configuration with synchronous replication across zones, automated failover, tested backups, point-in-time recovery, and regular restore drills.
- Cache catalog reads so they remain available during some database degradation, but fail closed for bookings if the authoritative inventory store cannot confirm a transaction. Never accept a booking based only on a cache.
- For regional resilience, maintain tested disaster-recovery replicas and define recovery point/time objectives. A failover must fence the previous writer to prevent split-brain inventory updates.
- For active-active global booking, assign each event's inventory to a single write region or adopt a globally consistent transactional database. Independent regional counters with asynchronous replication can oversell and are not an acceptable correctness strategy.
- Four nines (~52 minutes of downtime per year) requires measured service-level objectives, redundancy, operational alerting/on-call, capacity planning, and failure testing; it is not achieved by application code alone.

## 11. README deliverables

The top-level README should include:

- Prerequisites and exact local setup/run commands.
- How to run migrations/seeds and start frontend/backend.
- Test, lint, and build commands.
- Sample API requests/responses or a link to a concise API section.
- Explanation of transaction locking, idempotency, and the concurrency test.
- Trade-offs and decisions from Section 9.
- Production-oriented scale, latency, and availability approach from Section 10, clearly labeled as design intent rather than implemented infrastructure.

## 12. Acceptance criteria checklist

### Functional requirements

- [ ] The catalog displays an event and all three ticket tiers: VIP, Front Row, and General Admission.
- [ ] Tier prices are shown in USD and match the required prices: VIP $100, Front Row $50, and GA $10.
- [ ] The UI and API expose current available ticket quantities per tier.
- [ ] A user can submit a booking for one or more tickets (1–10) in a tier.
- [ ] The server calculates the total from its configured tier price using integer cents; client-supplied prices are ignored.
- [ ] A successful simulated payment produces a booking confirmation (`201`) with its tier, quantity, and total.
- [ ] A simulated payment failure is clearly reported (`402`) and does not consume inventory.
- [ ] The UI handles loading, success, invalid input, insufficient inventory, payment failure, and network/API errors.

### Correctness and concurrency

- [ ] Booking validation rejects unknown tiers/events, out-of-range quantities, and malformed or missing idempotency keys.
- [ ] Inventory updates and booking creation are committed atomically in a PostgreSQL transaction.
- [ ] Bookings are all-or-nothing; a request for more tickets than remain is rejected with `409` and books nothing.
- [ ] Concurrent booking requests cannot reduce inventory below zero or confirm more tickets than were initially available.
- [ ] A repeated request with the same idempotency key and payload returns the original status and body without creating another booking or decrementing inventory again.
- [ ] Reusing an idempotency key with a different payload returns `422` and does not change inventory.
- [ ] Database errors and failed transactions do not return a success-shaped booking response or leave inventory partially updated.
- [ ] Code comments identify the database locking/transaction behavior that prevents double-booking.

### Usability and documentation

- [ ] The booking flow is usable on narrow and desktop viewports and supports keyboard operation for its controls.
- [ ] The UI prevents accidental duplicate submissions while a request is in flight and refreshes availability after an attempt.
- [ ] The top-level README has tested local setup, run, migration/seed, and test instructions.
- [ ] The README explains concurrency protection, idempotency, and the important implementation trade-offs.
- [ ] The README discusses the 99.99% availability, ~1,000,000 DAU, ~50,000 concurrent-user, and p95 < 500 ms goals as production design intent, not as measured guarantees of the local implementation.

### Verification

- [ ] Backend tests cover catalog behavior, booking validation, successful booking, simulated payment failure, and insufficient inventory.
- [ ] PostgreSQL-backed integration tests verify idempotent replay (including concurrent same-key requests) and idempotency-key payload conflicts.
- [ ] A concurrency test proves confirmed bookings never exceed available inventory under simultaneous requests.
- [ ] Frontend checks/build and backend tests pass using the commands documented in the README.
- [ ] A manual smoke test successfully books tickets, simulates a payment failure, and confirms availability is updated correctly.
