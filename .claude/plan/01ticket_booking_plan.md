# Ticket Booking — Implementation Plan

Spec: [`.claude/specs/01_ticket_booking.md`](../specs/01_ticket_booking.md). Section numbers (§) below refer to the spec.

## Context

The spec defines a concert ticket booking system with race-safe inventory and idempotent bookings. **Phase 1 (setup) is done**: `app/` (Vite React TS, nginx Docker image), `server/` (Go 1.23, `net/http`, `pgx` v5.7.2, `godotenv`), `docker-compose.yml` (db + server + app), and embedded migrations that already create every table in §3 and seed one event (`4b7f6c1e-…9e10`; VIP 50, FRONT_ROW 100, GA 500). Working today: `GET /healthz` and `GET /api/events`.

This plan covers the rest: the booking API (Phase 2), the booking UI (Phase 3), and the concurrency tests and docs (Phase 4).

## Existing code to reuse

| What | Where |
|------|-------|
| `writeJSON`, `writeError` (spec error shape) | `server/internal/httpapi/respond.go` |
| Router, middleware (logging, recover, CORS already allows `Idempotency-Key` and exposes `Idempotent-Replayed`) | `server/internal/httpapi/router.go`, `middleware.go` |
| `store.Store`, `ListEvents`, `tierDisplayNames` | `server/internal/store/events.go` |
| `database.Connect`, `database.Migrate` (advisory-locked, embedded SQL) | `server/internal/database/database.go` |
| Schema: `bookings`, `idempotency_records` (with `response_status`, `response_body jsonb`) | `server/internal/database/migrations/0001_init.sql` |
| API client `request<T>`, `ApiError`, types | `app/src/api/client.ts`, `app/src/api/types.ts` |
| `formatCents` | `app/src/utils.ts` |

No schema changes are needed. New IDs use PostgreSQL's built-in `gen_random_uuid()`, so no UUID library is needed in Go.

---

## Phase 2 — Backend booking API

### 2.1 Domain package `server/internal/booking/` (new)

- `tiers.go`: the tier enum (`VIP`, `FRONT_ROW`, `GA`) with display names and prices. Move `tierDisplayNames` here from `store/events.go` so there is one source of truth. Prices stay in the DB (`ticket_inventory.price_cents`) as the authority used for totals.
- `request.go`:
  - `type Request struct { EventID, Tier string; Quantity int; MockUserID string; SimulatePaymentFailure bool; IdempotencyKey string }`.
  - `Validate() error` returns a typed `*ValidationError{Code, Message}`, following §4:
    - quantity must be 1–10;
    - tier must be in the enum;
    - `eventId` must be a valid UUID (regex);
    - `mockUserId` must be 1–64 characters after trimming;
    - the key is required (`MISSING_IDEMPOTENCY_KEY`) and must be 1–255 printable ASCII characters (`INVALID_IDEMPOTENCY_KEY`).
  - `Normalize()`: trim fields and lowercase `eventId`.
  - `Hash() string`: SHA-256 hex of `eventId|tier|quantity|simulatePaymentFailure` (§3).
- `payment.go`: `type PaymentSimulator interface { Charge(ctx, amountCents int, simulateFailure bool) error }`, with a `LocalSimulator` that fails only when `simulateFailure` is set. It's deterministic and makes no network call (§5 step 5).
- `errors.go`: sentinel domain errors (`ErrEventNotFound`, `ErrInsufficientInventory`, `ErrIdempotencyKeyReused`) and one table mapping each code to its HTTP status (§4).

### 2.2 Transactional booking in `server/internal/store/bookings.go` (new)

`func (s *Store) Book(ctx, req booking.Request, hash string, pay booking.PaymentSimulator) (Result, error)`, where `Result{Status int; Body []byte; Replayed bool}`.

This implements §5 steps 2–7 in a single `pgx` transaction, with `defer tx.Rollback(ctx)` immediately after `Begin`:

1. `INSERT INTO idempotency_records (mock_user_id, idempotency_key, request_hash) VALUES (…) ON CONFLICT DO NOTHING`.
   - If 0 rows are affected, run `SELECT request_hash, response_status, response_body`.
   - Same hash: return the stored status and body with `Replayed=true`.
   - Different hash: return `ErrIdempotencyKeyReused`.
   - Add a comment explaining that a concurrent same-key insert blocks on the PK until the first transaction finishes.
2. `SELECT price_cents, available_quantity FROM ticket_inventory WHERE event_id=$1 AND tier=$2 FOR UPDATE`. If there's no row, return `ErrEventNotFound`. Add a comment explaining that this row lock serializes all bookings for the tier.
3. If `available < quantity`, return `ErrInsufficientInventory` (all-or-nothing). The deferred rollback also releases the key claim.
4. Compute `total = price * quantity` from the DB price, then call `pay.Charge`.
5. On payment failure: insert a `bookings` row with `status='payment_failed'` and leave inventory unchanged. The response is 402 with the body `{"error":{"code":"PAYMENT_FAILED",…},"booking":{…status:"payment_failed"}}`.
6. On success: `UPDATE ticket_inventory SET available_quantity = available_quantity - $q`, then insert a `confirmed` booking (`RETURNING id, created_at`). The response is 201 with `{"booking":{…}}`.
7. `UPDATE idempotency_records SET booking_id, response_status, response_body`, then `Commit`. If the commit fails, return the error so the handler sends 500.

Keep the JSON marshalling of the response body in the store: the stored bytes are exactly what gets replayed.

### 2.3 HTTP handler `server/internal/httpapi/bookings.go` (new)

- Route: `POST /api/bookings` in `NewRouter`. Pass a `booking.PaymentSimulator` into `handlers`.
- Read the body through `http.MaxBytesReader` (1 MB limit) and decode it with `encoding/json`, *without* `DisallowUnknownFields`, so any client price field is ignored (§4). A malformed body or a non-integer quantity returns 400 `INVALID_REQUEST`.
- Read `Idempotency-Key` from the header, then validate the request (400 on failure) and call `store.Book`.
- Write `Result.Body` as-is with `Result.Status`. Set `Idempotent-Replayed: true` when the result is a replay.
- Map domain errors through the table in 2.1. Anything else returns 500 `INTERNAL_ERROR` and is logged.
- Change `NewRouter` to take a small interface (`Booker`, `EventLister`) instead of `*store.Store`, so the handler tests can use fakes.

### 2.4 Backend tests

- **Unit** (`booking/request_test.go`, `httpapi/bookings_test.go`, table-driven):
  - every validation rule and boundary (quantity 0, 1, 10, 11; key 255 and 256 characters; non-ASCII key);
  - hash stability and sensitivity to each field;
  - error-to-status mapping;
  - the handler with a fake `Booker`: malformed JSON, missing key, replay header, price field ignored.
- **Integration** (`store/bookings_integration_test.go`):
  - Gated on `TEST_DATABASE_URL`; the test is skipped if it's unset.
  - `TestMain` connects and runs `database.Migrate`.
  - Each test creates its own event and inventory with fresh UUIDs, and a cleanup helper deletes them, so tests are isolated from the seed and from each other.
  - Cases: valid booking (201, inventory decremented); payment failure (402, inventory unchanged, `payment_failed` row); insufficient inventory (409, nothing written, key reusable afterwards); unknown event (404); 201 replay and 402 replay (same body, `Replayed`, no second decrement); key reuse with a different payload (422, inventory unchanged); `ListEvents` output.

**Exit check:** `go vet ./...` and `go test -race ./...` pass with `TEST_DATABASE_URL` set. curl smoke tests for 201, 402, 409, 422 and a replay.

---

## Phase 3 — Frontend booking flow

### 3.1 API layer (`app/src/api/`)

- `types.ts`: add `BookingRequest`, `Booking`, and `BookingOutcome`, a discriminated union:
  - `confirmed`
  - `payment_failed`
  - `rejected` (a 4xx response, with `code` and `message`)
  - `retryable` (network error, timeout or 5xx)
- `client.ts`: add `createBooking(req, idempotencyKey)`.
  - It uses `fetch` with an `AbortController` timeout of about 10 s.
  - It returns a `BookingOutcome` instead of throwing: 402 becomes `payment_failed`, and other 4xx responses become `rejected` with the server's code.
  - It reads the `Idempotent-Replayed` header.

### 3.2 State and hooks (`app/src/hooks/`, new)

- `useMockUserId()`: generate `crypto.randomUUID()` once and persist it in `localStorage` (§6).
- `useEvents()`: move the loading, error, retry and ready logic out of `App.tsx`, and expose `refresh()`.
- `useBooking()`: owns the idempotency-key lifecycle (§6).
  - Create the key on first submit.
  - **Keep** it only when the outcome is `retryable`.
  - **Clear** it on `confirmed`, `payment_failed` or `rejected`, and whenever the form's tier, quantity or toggle changes.
  - Expose `pending`, `outcome`, `submit` and `retry`.

### 3.3 Components (`app/src/components/`, new)

- `TierSelector`: a radio group (keyboard-accessible natively) showing name, price and availability. Sold-out tiers are disabled and labelled "Sold out".
- `BookingForm`:
  - A quantity `<input type="number" min=1 max=min(10, available)>` with an inline "only N left" message.
  - The estimated total via `formatCents(price * qty)`, clearly labelled as an estimate.
  - A demo toggle labelled "Simulate payment failure (demo)".
  - The submit button is disabled while a request is pending.
- `BookingResult`:
  - On success, a confirmation showing booking ID, tier, quantity and total.
  - On error, distinct messages for payment failure, insufficient inventory, validation errors and a retryable network error. The retryable case gets a **Retry** button that reuses the same key.
  - Use `role="status"` for results and `role="alert"` for errors.
- `App.tsx`: compose the event header with these components, and call `refresh()` after every booking attempt (§6).
- Styling: extend `index.css` with a responsive single-column layout, visible focus styles and simple state colours. No UI library.

### 3.4 Frontend tests

- Add `vitest`, `@testing-library/react`, `@testing-library/user-event` and `jsdom`, plus an `npm test` script.
- Cover: tiers and prices rendering; quantity bounds; button disabled while pending; success; 402, 409 and network-error messages; key reused on retry and a new key after a definitive response (mock `fetch`).

**Exit check:** `npm run lint`, `npm run build` and `npm test` pass. In the browser (`npm run dev`), a booking succeeds, a simulated failure shows a clear message, and availability refreshes.

---

## Phase 4 — Concurrency tests, docs and final verification

### 4.1 Concurrency tests (`server/internal/store/concurrency_integration_test.go`)

All of these use `TEST_DATABASE_URL` and an isolated event.

- **Oversell:** inventory 10; 50 goroutines, each with a distinct key, booking quantity 1 behind a shared start barrier. Assert exactly 10 results are 201 and 40 are 409, final `available_quantity = 0`, and the sum of confirmed quantities is 10.
- **Mixed quantities:** inventory 10; 30 goroutines booking random quantities from 1 to 4. Assert the confirmed sum equals `10 - final available`, the confirmed sum is at most 10, and the final available count is at least 0.
- **Same-key race:** 20 goroutines with an identical key and payload. Assert exactly one `bookings` row, a decrement of exactly `quantity`, every response 201 with an identical body, and 19 replays.
- Run with `go test -race`. Set the pool size via `pool_max_conns` in the test URL so the connections actually contend.

### 4.2 README (top-level, per §11)

- Prerequisites and Docker/local run steps (update the "Status" line).
- Test commands, including `TEST_DATABASE_URL` (suggest a separate `concert_test` database).
- API section with curl examples for each status code.
- "How double-booking is prevented" (row lock, transaction, all-or-nothing) and "Idempotency".
- Trade-offs (§9), and scale, latency and availability (§10), labelled as design intent.

### 4.3 Final verification

1. `docker compose up --build` from a clean state (`down -v` first). Then:
   - open http://localhost:3000;
   - book VIP ×2 and check the success message and that 48 remain;
   - book with the payment-failure toggle on and check the 402 message and that availability is unchanged;
   - request more tickets than remain and check the 409 message.
2. curl: send the same `Idempotency-Key` twice and check the identical body and `Idempotent-Replayed: true`. Then reuse it with a different quantity and check for 422.
3. `cd server && go vet ./... && TEST_DATABASE_URL=… go test -race ./...`
4. `cd app && npm run lint && npm test && npm run build`
5. Tick each item in §12 of the spec.

## Files at a glance

- **New (server):** `internal/booking/{tiers,request,payment,errors}.go` and tests; `internal/store/bookings.go`; `internal/store/*_integration_test.go`; `internal/httpapi/bookings.go` and tests.
- **Modified (server):** `internal/httpapi/router.go` (route, interfaces), `internal/store/events.go` (use `booking` tiers), `cmd/api/main.go` (wire the payment simulator).
- **New (app):** `src/hooks/{useMockUserId,useEvents,useBooking}.ts`, `src/components/{TierSelector,BookingForm,BookingResult}.tsx`, test files, `vitest` config.
- **Modified (app):** `src/api/{types,client}.ts`, `src/App.tsx`, `src/index.css`, `package.json`.
- **Modified (root):** `README.md`.
