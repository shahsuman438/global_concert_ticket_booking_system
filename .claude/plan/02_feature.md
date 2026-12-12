# 02 — Features F1–F7: Implementation Plan

Spec: [`.claude/specs/02_feature.md`](../specs/02_feature.md). AC, AA and SC numbers refer to it.

## Context

The app books 1–10 tickets of one tier, on one page that lists every event with its booking form. The spec adds multi-tier booking (F1), a multi-event home page (F2) with separate booking pages (F3), lazy loading (F4), search (F5), a not-found page (F6) and a required email at checkout (F7), without losing the no-oversell and safe-retry guarantees or breaking the old SPA during rollout. Spec decisions D1–D6 are taken as proposed. No new runtime dependencies.

## Existing code to reuse

| What | Where |
|------|-------|
| `Store.Book`, `replay` (transaction shape, stored-bytes replay) | `server/internal/store/bookings.go` |
| `Request.Normalize/Validate/Hash`, `booking.Error`, `LookupTier` | `server/internal/booking/` |
| `writeJSON`, `writeError`, `writeDomainError`, `newTestRouter` | `server/internal/httpapi/` |
| `database.Migrate` (embedded, advisory-locked), `newFixture` | `server/internal/database/`, `store/helpers_integration_test.go` |
| `createBooking` (never throws), `ApiError`, `request<T>` | `app/src/api/client.ts` |
| `useBooking` key lifecycle, `newId`, `formatCents`, `stubApi` | `app/src/hooks/`, `app/src/utils.ts`, `app/src/test/fakeApi.ts` |

---

## Phase 1 — Schema and booking backend (F1, F7)

### Migrations (new files; never edit applied ones)

- `0003_booking_items.sql`
  - `booking_items(booking_id uuid REFERENCES bookings ON DELETE CASCADE, event_id, tier, quantity CHECK > 0, unit_price_cents CHECK > 0, PK (booking_id, tier), FK (event_id, tier) → ticket_inventory)`.
  - Backfill from `bookings` with `INSERT … SELECT … ON CONFLICT DO NOTHING`.
  - Make `bookings.tier`, `quantity`, `unit_price_cents` nullable. Add `customer_email text` (nullable).
  - Add FK `bookings.event_id → events`, because the composite FK no longer applies when `tier` is NULL.
- `0004_seed_events.sql`: at least 60 events from `generate_series`, fixed UUIDs, dates relative to `now()`, including `few_left` and `sold_out` stock.

### Domain (`booking/`)

- `request.go`
  - Add `Items []Item` and `Email`. Keep `Tier`/`Quantity` as the legacy form.
  - `Normalize` turns a legacy request into one item and marks it legacy. It trims the email and lowercases its domain.
  - `Validate`: both forms at once is invalid; 1–3 distinct tiers, each at least 1, sum at most 10. Email, when present: ≤254 characters, `net/mail.ParseAddress` result equal to the input, dot in the domain.
  - `Hash`: one item gives today's string `eventId|tier|qty|flag`; several give `eventId|TIER:qty,…(sorted by tier)|flag`. Append `|email` only when present.
  - `Booking` gains `Items` (with `lineTotalCents`); `tier`, `quantity`, `unitPriceCents` are `omitempty` and set only for legacy requests.
- `errors.go`: add `Details` to `Error`, `EVENT_CLOSED` (409), `SERVICE_BUSY` (503). `InsufficientInventory` takes a list of short tiers; the message for one tier stays as it is now.

### Transaction (`store/bookings.go`)

1. `Begin`, `defer Rollback`, `SET LOCAL lock_timeout = '3s'`.
2. Claim the key; replay as today. A replay stays valid after the event has started.
3. One query locks all rows: join `events`, `tier = ANY($2)`, `ORDER BY i.tier FOR UPDATE OF i`.
4. Fewer rows than items → `EVENT_NOT_FOUND`. `starts_at <= now()` → `EVENT_CLOSED`. Collect every short tier → `409`.
5. Total from database prices, `Charge`, then on success decrement each tier.
6. Insert `bookings` (header, `customer_email`) and `booking_items`, for declines too.
7. Store the response, commit.

SQLSTATE `55P03` from any statement maps to `SERVICE_BUSY`. The handler adds `Retry-After` and `writeError` carries `details`. The SPA already treats 5xx as retryable with the same key.

### Tests

- Unit: item and email rules; hash equal for reordered items and unchanged for legacy one-item requests (pin a literal hash from the current code **before** editing `Hash`).
- Integration: keep the existing tests as legacy-form coverage; `f.bookings` sums `booking_items`. Add multi-tier success, partial shortage, decline, reorder replay, changed quantity or email → 422, closed event, lock timeout (hold the row in a second tx) then retry.
- Concurrency: overlapping tier sets in opposite request order; assert no errors other than 409 and per-tier conservation.
- Backfill: in a temporary schema apply 0001–0002, insert a booking, apply 0003 (new test in `database/`).
- Logging: capture the `slog` output and error bodies; the test email appears in neither.

**Done when:** AC1.4–AC1.8, AC7.2 (invalid email), AC7.3, AC7.5, AC7.6 and AA2 pass.

---

## Phase 2 — Catalog APIs (F2, F3, F5)

- `0005_catalog_indexes.sql`: `CREATE EXTENSION IF NOT EXISTS pg_trgm`; index `events (starts_at, id)`; GIN trigram index on `lower(name)`.
- `store/events.go`
  - `ListEvents(ctx, filter)`: pick `limit+1` future events first, then aggregate their inventory with `LEFT JOIN LATERAL` (min price, availability, and `tiers` for compatibility).
  - Build the `WHERE` from only the filters present, so indexes are used. Escape `%`, `_`, `\` in `q`.
  - `GetEvent(ctx, id)`: returns past events too.
- `httpapi/events.go` (new)
  - Parse and validate `limit`, `cursor`, `q`, `startsFrom`, `startsBefore`.
  - The cursor is base64url of `(startsAt with nanoseconds, id, filter fingerprint)`; a mismatch is 400. Pagination is `(starts_at, id) > (…)`.
  - `GET /api/events/{id}`: malformed or unknown → `404 EVENT_NOT_FOUND`.
  - 2 s context deadline, the spec's `Cache-Control` values; `writeError` sets `no-store`.
- `router.go`: extend `EventLister`; update `fakeEvents`.
- `config.go` / `database.Connect`: `DB_MAX_CONNS` with a fixed default (20) via `pgxpool.ParseConfig`; add it to `.env.example` files and compose.
- Tests: handler validation, cursor and headers; integration for ordering, ties on `starts_at`, full paging with no duplicates, past events hidden, name and date boundaries. List tests insert uniquely named events (seed data is also present) and the leftover sweep must match them by venue.

**Done when:** tests pass and AA4 holds.

---

## Phase 3 — Routing and pages (F1/F7 UI, F2, F3, F6)

- `src/router/`: `useRoute` (`useSyncExternalStore` on `popstate`), `navigate(to, {replace})`, and a `Link` that intercepts only unmodified left clicks.
- `src/pages/`: `HomePage`, `EventPage` (lazy, behind `Suspense` and an error boundary that offers reload if a chunk fails), `NotFoundPage` (adds `noindex`).
- `App.tsx`: match routes; unknown paths and `EVENT_NOT_FOUND` call `navigate('/404', {replace: true})`. Other load failures show retry and keep the URL.
- `api/`: new types; `listEvents`, `getEvent` with timeout, `AbortSignal` and two retries with backoff and jitter (not on 4xx).
- Booking form: replace `TierSelector` with per-tier quantity inputs starting at 0, a running total, the limit messages and a required `type="email"` field with an announced error.
- `useBooking`
  - Save `{key, request}` to `sessionStorage` per event **before** sending, so leaving mid-request is covered.
  - Clear it on a definitive outcome. On mount, restore it as a retryable state.
  - "Same request" compares items regardless of order, plus email.
  - Storage failures are caught and ignored.
- `BookingResult`: all lines, the submitted email, `EVENT_CLOSED` title. A started event shows "Booking closed" and no form.
- Tests: update `fakeApi` and `App.test.tsx`; add route, 404, modified-click, form-limit, email and restored-retry tests.

**Done when:** AC1.1–1.3, AC2.*, AC3.1–3.3, AC3.5–3.7, AC6.*, AC7.1, AC7.4, AC7.7 pass.

---

## Phase 4 — Lazy loading and search (F4, F5)

- `useEventList` held in `App`, so loaded pages survive visiting a booking page. It fetches only on the home route, allows one request in flight, and drops responses from an older filter set (generation counter plus abort).
- `EventList`: `IntersectionObserver` sentinel, "Load more" button, per-page retry, end-of-list message. Stub the observer in `test/setup.ts`.
- `SearchBar`: name (300 ms debounce) and date. State lives in the URL via `replaceState`. The day becomes `[local midnight, next local midnight)`, built with `new Date(y, m, d+1)` so DST is handled.
- Scroll: `history.scrollRestoration = 'manual'`; store `scrollY` in history state before leaving and restore after the cached list renders. "Back to events" uses `history.back()` when the user came from the list.

**Done when:** AC3.4, AC4.*, AC5.* pass.

---

## Phase 5 — Verification and docs

1. `cd server && go vet ./...`, then `go test ./...` with `TEST_DATABASE_URL` pointing at `concert_test` (without it the integration tests are skipped). `cd app && npm run lint && npm test && npm run build`.
2. `docker compose up --build`, both on the existing volume (tests the upgrade) and on a fresh one. Walk through: search, scroll to the end, open an event, book 5 VIP + 3 Front Row, decline a payment, visit `/abc`.
3. AA1: stop `db` and book; nothing shows as confirmed.
4. AA3: build the SPA from commit `eaba063` in a git worktree, run it against the new API, list and book.
5. SC1–SC3: `server/scripts/seed_load.sql` (10,000 events, separate database), `EXPLAIN` the three queries, a stdlib load tool in `server/cmd/loadtest` reporting p95, run against two API processes on different ports.
6. Update `README.md` (API, trade-offs, smoke test) and `.claude/CLAUDE.md` (multi-row ordered locking, `booking_items`, new routes, layout).

## Phase 6 — Later release, not part of this work

After no old instances or clients remain: re-run the backfill, drop the three old `bookings` columns, remove the legacy request, response and list fields, and make `email` required. **Until then only the new UI enforces email; the API accepts a booking without one.**
