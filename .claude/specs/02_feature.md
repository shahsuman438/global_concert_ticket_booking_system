# 02 — Multi-tier booking, event catalog, search, routing and checkout email

Extends [01_ticket_booking.md](01_ticket_booking.md). Everything in that spec still applies unless this one says otherwise.

## 1. Scope

| # | Feature |
|---|---------|
| F1 | Book seats from several tiers in one booking (e.g. 5 VIP + 3 Front Row) |
| F2 | Home page lists multiple events |
| F3 | Clicking an event opens its booking page |
| F4 | Home page loads events lazily |
| F5 | Search events by name or date |
| F6 | Invalid URLs go to a "Page not found" page |
| F7 | The user must enter an email address at checkout |

"Seats" means a quantity per tier. Seat maps and assigned seating stay out of scope, as do accounts, real payments and event administration.

### 1.1 Decisions to confirm

The spec is written using the proposed answer to each.

| # | Question | Proposed answer |
|---|----------|-----------------|
| D1 | Is the 10-ticket limit per tier or per booking? | Per booking, summed over tiers. |
| D2 | Does "new page" mean a new route or a new browser tab? | A new route in the same tab. Events are real links, so Ctrl/middle-click opens a new tab. |
| D3 | Add a routing library? | No. Three routes can use the History API. |
| D4 | Can a user book an event that has already started? | No. It is hidden from the list and booking is rejected. |
| D5 | Whose time zone does date search use? | The user's, matching how dates are displayed. |
| D6 | Is a confirmation email sent, or the address verified? | No. It is validated for format and stored with the booking. |

## 2. Routes and API overview

| SPA route | Page |
|-----------|------|
| `/` (`?q=&date=`) | Event list and search |
| `/events/:eventId` | Booking page |
| `/404` and anything else | Page not found |

| Endpoint | Change |
|----------|--------|
| `GET /api/events` | Now paginated and searchable; returns summaries |
| `GET /api/events/{id}` | New: one event with tier inventory |
| `POST /api/bookings` | Accepts several tiers |

## 3. Features and acceptance criteria

### F1 — Multi-tier booking

**Request**

```json
{
  "eventId": "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10",
  "items": [
    { "tier": "VIP", "quantity": 5 },
    { "tier": "FRONT_ROW", "quantity": 3 }
  ],
  "mockUserId": "demo-user",
  "email": "fan@example.com",
  "simulatePaymentFailure": false
}
```

**Response (`201`)**

```json
{
  "booking": {
    "id": "…",
    "eventId": "…",
    "items": [
      { "tier": "VIP", "quantity": 5, "unitPriceCents": 10000, "lineTotalCents": 50000 },
      { "tier": "FRONT_ROW", "quantity": 3, "unitPriceCents": 5000, "lineTotalCents": 15000 }
    ],
    "totalPriceCents": 65000,
    "status": "confirmed",
    "createdAt": "…"
  }
}
```

**Rules**

- `items` holds 1–3 entries with distinct tiers, each quantity at least 1, and a sum of at most 10. Anything else is `400 INVALID_REQUEST`.
- The whole booking is all-or-nothing across tiers, in one transaction.
- Lock all requested inventory rows in one deterministic order (`ORDER BY tier … FOR UPDATE`), so that overlapping bookings cannot deadlock. This replaces the "at most one inventory row" rule in spec 01 §5.
- Set a transaction `lock_timeout` (3 s). On expiry, roll back and return `503 SERVICE_BUSY` with `Retry-After`.
- The request hash is independent of item order. A one-item request must hash exactly as it does today, so retries in flight during a deployment still replay.
- `409 INSUFFICIENT_INVENTORY` names every short tier and its remaining quantity, in `message` and in a new `error.details` array.

**Data model** (new migration): add `booking_items (booking_id, event_id, tier, quantity, unit_price_cents)` with primary key `(booking_id, tier)` and a foreign key to `ticket_inventory`. `bookings` keeps the header and total. Backfill one item per existing booking.

**Acceptance criteria**

- [ ] AC1.1 The booking page has a quantity selector for every tier, starting at 0, and a running total.
- [ ] AC1.2 A user can book 5 VIP + 3 Front Row in one submission and gets one booking ID, both lines and a total of $650.
- [ ] AC1.3 Submit is disabled when the total is 0 or above 10, or a tier exceeds its availability. The reason is shown.
- [ ] AC1.4 If any tier is short, the response is `409` and no tier's inventory changes.
- [ ] AC1.5 A declined payment records one `payment_failed` booking with its items and consumes nothing.
- [ ] AC1.6 Replaying the same key with the items reordered returns the stored response byte for byte. Changing any quantity returns `422`.
- [ ] AC1.7 A concurrency test with overlapping tier sets in differing request order shows no deadlock, no oversell, and confirmed + remaining equal to the starting stock for every tier.
- [ ] AC1.8 Bookings made before the migration have matching `booking_items` rows.

### F2 — Event list

**`GET /api/events?limit=20&cursor=…`**

```json
{
  "events": [{
    "id": "…", "name": "…", "venue": "…", "startsAt": "…",
    "minPriceCents": 1000,
    "availability": "available"
  }],
  "nextCursor": "opaque-or-null"
}
```

- Only events with `startsAt` in the future, ordered by `(startsAt, id)`.
- `availability` is `available`, `few_left` (10% or less of all seats remain) or `sold_out`.
- `limit` defaults to 20 with a maximum of 50. A bad `limit` or `cursor` is `400 INVALID_REQUEST`.
- Seed, in a new migration, at least 60 events with future dates and varied stock, including sold-out ones. The current seeded event is dated 2026-12-31 and would drop out of the list after that.

**Acceptance criteria**

- [ ] AC2.1 The home page shows each event's name, venue, date, starting price and availability.
- [ ] AC2.2 Events appear soonest first; past events do not appear.
- [ ] AC2.3 Sold-out events are labelled and can still be opened.
- [ ] AC2.4 Loading, empty and error-with-retry states are each shown.

### F3 — Booking page

**`GET /api/events/{id}`** returns `{ "event": … }` with the tier array used today. An unknown or malformed ID is `404 EVENT_NOT_FOUND`.

- A booking for a started event returns `409 EVENT_CLOSED` and is not stored against the key.
- Because the user can now navigate away, keep an unresolved attempt (key and request) in `sessionStorage`, per event, until a definitive answer. Without this, leaving after a timeout and submitting again could book twice.

**Acceptance criteria**

- [ ] AC3.1 Clicking an event opens `/events/:eventId` without a full page reload.
- [ ] AC3.2 Ctrl/middle-click opens the event in a new tab.
- [ ] AC3.3 Opening or reloading the URL directly shows the same page.
- [ ] AC3.4 Back returns to the list with the same search, loaded events and scroll position.
- [ ] AC3.5 Availability is refreshed after every booking attempt.
- [ ] AC3.6 A started event shows "Booking closed" with no form, and the API rejects bookings for it.
- [ ] AC3.7 After a timeout, navigating away and back offers a retry that uses the same key.

### F4 — Lazy loading

- The home page fetches the first page, then the next when the user nears the end of the list (`IntersectionObserver`).
- A "Load more" button is the keyboard and fallback route.
- The booking page code is split out with `React.lazy`.
- Keyset (cursor) pagination, not `OFFSET`, so cost stays flat on deep pages.

**Acceptance criteria**

- [ ] AC4.1 The first load requests only 20 events.
- [ ] AC4.2 Scrolling near the end loads the next page once, with no duplicate requests.
- [ ] AC4.3 Paging through all seeded events shows each exactly once.
- [ ] AC4.4 A failed page keeps the loaded events and offers a retry for that page only.
- [ ] AC4.5 When `nextCursor` is null, loading stops and the end of the list is indicated.
- [ ] AC4.6 Booking page code is not downloaded on the home page.

### F5 — Search by name or date

**`GET /api/events?q=&startsFrom=&startsBefore=`** plus the pagination parameters.

- `q`: case-insensitive substring of the event name, trimmed, at most 100 characters. `%` and `_` are matched literally.
- `startsFrom` (inclusive) and `startsBefore` (exclusive): RFC 3339 instants. The client derives them from the chosen day in the user's time zone.
- Filters combine with AND. Invalid values are `400`.
- A cursor belongs to one set of filters; changing filters restarts from the first page.

**Acceptance criteria**

- [ ] AC5.1 Typing part of a name, in any case, shows only matching events.
- [ ] AC5.2 Choosing a date shows only events starting on that day in the user's time zone, including ones just after midnight or just before it.
- [ ] AC5.3 Name and date can be used together or alone, and cleared.
- [ ] AC5.4 Input is debounced (300 ms), and a late response to an older query never replaces newer results.
- [ ] AC5.5 Search state is in the URL, so it survives reload and can be shared.
- [ ] AC5.6 No matches shows a "no events found" message with a way to clear the search.
- [ ] AC5.7 Search results lazy load as in F4.

### F6 — Page not found

- An unknown route, or `/events/:eventId` with a malformed or unknown ID, replaces the current history entry with `/404`.
- A network error, timeout or `5xx` is **not** "not found". Show an error with retry and keep the URL.
- Unknown API routes keep returning the JSON `404`.
- nginx serves the SPA with HTTP `200` for any path, so this is a client-side 404. Add `noindex` to the page.

**Acceptance criteria**

- [ ] AC6.1 `/abc` and `/events/abc/xyz` show "Page not found" with a link to the home page.
- [ ] AC6.2 `/events/not-a-uuid` and an unused UUID do the same.
- [ ] AC6.3 Back from the 404 page does not return to the invalid URL.
- [ ] AC6.4 With the API down, a valid event URL shows a retryable error instead.

### F7 — Email at checkout

The booking form has a required email field, submitted with the booking as `email`.

**Rules**

- Trimmed, at most 254 characters, one plain address (`local@domain.tld`, no display name). The domain is lowercased. Otherwise `400 INVALID_REQUEST`.
- The server validates it; the client check is only for early feedback.
- Stored as `bookings.customer_email`, for confirmed and `payment_failed` bookings (new migration). The column is nullable because older bookings have none.
- The email is part of the request hash and of the frontend's "same request" check. A request without one (compatibility window, §4) hashes as it does today.
- It is personal data: never in logs, URLs, error messages or catalog responses, and not echoed in the booking response. The confirmation shows the address the client submitted.
- The pending attempt in `sessionStorage` (F3) holds it only until a definitive answer.
- It does not identify the user: there are no accounts, and `mockUserId` still scopes idempotency keys.

**Acceptance criteria**

- [ ] AC7.1 The form cannot be submitted with an empty or malformed email, and the field shows why.
- [ ] AC7.2 The API rejects a missing or invalid email with `400` and changes no inventory (a missing one only once the compatibility window closes).
- [ ] AC7.3 A booking stores the normalized address.
- [ ] AC7.4 The confirmation shows the email entered.
- [ ] AC7.5 The same key and email replays the stored response; the same key with a different email returns `422`.
- [ ] AC7.6 A test that books with a known address finds it in no server log line or error response.
- [ ] AC7.7 The field has a visible label, `type="email"` and `autocomplete="email"`, and its error is announced to screen readers.

## 4. Availability

| Area | Requirement |
|------|-------------|
| Writes | Fail closed: never confirm a booking unless the database transaction committed. |
| List cache | `Cache-Control: public, max-age=15, stale-while-revalidate=30, stale-if-error=300` |
| Detail cache | `Cache-Control: public, max-age=0, s-maxage=2`, so a CDN absorbs on-sale spikes and browsers always revalidate |
| Timeouts | 2 s database deadline on reads; client timeout on every GET |
| Retries | Reads retry twice with backoff and jitter. Bookings are retried only on user action, with the same key. |
| Degradation | A failed catalog request keeps already loaded data on screen |

**Deploying without downtime**

1. The migration adds `booking_items` and makes the old `tier`, `quantity` and `unit_price_cents` columns on `bookings` nullable.
2. Deploy the API first. For one release it also accepts the old `tier`/`quantity` body (and returns those fields for it), treats `email` as optional, and includes `tiers` in list responses, so the old SPA keeps working. Sending both `tier` and `items` is `400`.
3. Deploy the SPA.
4. Once no old instances or clients remain, re-run the backfill, drop the old columns, remove the compatibility fields and make `email` required.

**Acceptance criteria**

- [ ] AA1 With the database stopped, bookings return an error and nothing is shown as confirmed.
- [ ] AA2 Lock timeout returns `503`, and retrying with the same key succeeds once the lock is free.
- [ ] AA3 The old SPA can still list events and book against the new API.
- [ ] AA4 A test asserts the cache headers on both read endpoints; errors are sent `no-store`.

## 5. Scalability

| Concern | Requirement |
|---------|-------------|
| Stateless API | No server sessions or in-process inventory; the cursor carries all paging state |
| List query | Select the page of events first, then aggregate inventory for those events only |
| Indexes | `events (starts_at, id)`; `pg_trgm` GIN index on `lower(name)` |
| Bounded work | Every list is paginated; `q`, `limit` and `items` are capped |
| Hot events | A booking holds at most 3 row locks, with no network calls while holding them |
| Connections | Configurable pool size, with a fixed upper bound per instance |

**Acceptance criteria** (local checks with 10,000 test events; regression guards, not production guarantees)

- [ ] SC1 `EXPLAIN` shows index use for the list, deep cursor pages and name search of 3 or more characters.
- [ ] SC2 p95 under 200 ms for list and detail, and under 500 ms for booking, at 50 concurrent requests.
- [ ] SC3 Two API instances behind one database pass the concurrency tests with no oversell.

Production design intent, not built here: CDN for the SPA and catalog reads, read replicas for the catalog, edge rate limiting, and a waiting room for large on-sales. A replica may lag, so bookings always check the primary. See spec 01 §10.

## 6. Delivery order

| Phase | Contents | Done when |
|-------|----------|-----------|
| 1 | Migrations, seed events, multi-tier booking and email (F1, F7 backend) | AC1.4–AC1.8, AC7.2, AC7.3, AC7.5, AC7.6 pass |
| 2 | Paginated list, detail and search APIs | Handler and integration tests pass |
| 3 | Routing, event list, booking page, 404 (F1 and F7 UI, F2, F3, F6) | Their criteria pass |
| 4 | Lazy loading and search UI (F4, F5) | Their criteria pass |
| 5 | Cache headers, timeouts, load checks, README | §4 and §5 pass |

Integration tests need `TEST_DATABASE_URL`; without it they are skipped and do not count as passing. Update the invariants and layout in `.claude/CLAUDE.md` and the API section of `README.md` as part of the work.
