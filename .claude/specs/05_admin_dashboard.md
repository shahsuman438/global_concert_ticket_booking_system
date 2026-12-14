# 05 — Admin dashboard: events, bookings and printed tickets

Extends [01_ticket_booking.md](01_ticket_booking.md), [02_feature.md](02_feature.md), [03_modular_architecture.md](03_modular_architecture.md) and [04_async_task_queue.md](04_async_task_queue.md). Everything in them still applies unless this one says otherwise. It reverses one exclusion in spec 01 ("event administration UI") and two of spec 02 (event administration; fixed tiers).

## 1. Scope

| # | Feature |
|---|---------|
| A1 | Admin dashboard listing every event with its bookings, tickets sold and revenue |
| A2 | Admin creates an event with its own ticket categories, quantities and prices in US dollars |
| A3 | Admin lists bookings, paginated, searchable by booking ID or email, with a print option |
| A4 | A standard printable concert ticket, one per admission |
| A5 | Admin access is protected by a login key |

Out of scope: editing or deleting events or categories after creation, cancelling or refunding bookings, admin accounts and roles, an audit log, CSV export, bulk printing, check-in or ticket scanning, QR codes or barcodes, PDF generation, and emailing printed tickets.

### 1.1 Decisions to confirm

The spec is written using the proposed answer to each.

| # | Question | Proposed answer |
|---|----------|-----------------|
| D1 | How is the admin authenticated? There are no accounts. | One shared login key, `ADMIN_LOGIN_KEY` (at least 12 characters), sent as `Authorization: Bearer`. Without it the admin API is disabled. No user accounts or roles. |
| D2 | Are ticket categories free-form, or chosen from VIP / Front Row / GA? | Free-form: the admin names each category. The three existing codes stay valid for existing events. |
| D3 | Can an event or its categories be changed after creation? | No. Creating is the only write. Editing needs rules for categories that already have bookings, so it is a later spec. |
| D4 | May admin responses contain the customer email? | Yes, on admin routes only, sent `no-store`. It is still never in a URL, log or error, so email search is a `POST` body. |
| D5 | What does the search box match? | A full booking ID, the start of one (4+ hex characters), or part of an email (3+ characters), case-insensitively. |
| D6 | Page numbers or Next / Previous? | Next / Previous with keyset cursors, as in spec 02 F4. No total count. |
| D7 | One printed ticket per booking or per admission? | Per admission: a booking of 5 VIP + 3 Front Row prints 8 tickets. |
| D8 | QR code or barcode on the ticket? | No. Nothing scans it yet, and it would need a new dependency. The ticket number is printed instead. |
| D9 | Which time zone does a ticket show? | The event's own. A new `events.time_zone` column holds it; existing events get `UTC`. |
| D10 | Ticket size? | 5.5 × 2 in (140 × 51 mm) with a tear-off stub, four per Letter or A4 page. |

## 2. Routes and API overview

| SPA route | Page |
|-----------|------|
| `/admin` | Sign-in if no login key is held, otherwise the event dashboard (A1) |
| `/admin/events/new` | Create event (A2) |
| `/admin/events/:eventId` | One event's figures and its bookings (A1, A3) |
| `/admin/bookings` | Bookings across all events (A3) |
| `/admin/bookings/:bookingId/print` | Printable tickets for one booking (A4) |

| Endpoint | Purpose |
|----------|---------|
| `GET /api/admin/events?limit=&cursor=&q=` | Events with booking figures, past ones included |
| `GET /api/admin/events/{id}` | One event with per-category figures |
| `POST /api/admin/events` | Create an event and its categories |
| `POST /api/admin/bookings/search` | List and search bookings |
| `GET /api/admin/bookings/{id}` | One booking with its event, for printing |

All admin endpoints require the login key (A5), answer `Cache-Control: no-store`, and use the error shape `{"error":{"code","message"}}`.

## 3. Features and acceptance criteria

### A5 — Admin access

- The server reads `ADMIN_LOGIN_KEY`. If it is unset or shorter than 12 characters, every `/api/admin/` route returns `404 NOT_FOUND`, and startup logs that the admin API is disabled and why: not set, or too short with its length (never the value).
- A request without `Authorization: Bearer <login key>`, or with a wrong one, gets `401 UNAUTHORIZED` with `WWW-Authenticate: Bearer`. The comparison is constant-time (compare SHA-256 digests with `crypto/subtle`).
- The `Authorization` header is never logged. CORS allows it and `GET, POST` on admin routes.
- The SPA sign-in page has a "Login key" field. It rejects a key shorter than 12 characters without calling the server, checks the key with `GET /api/admin/events?limit=1`, and keeps it in `sessionStorage`, so it never outlives the browser session. A new tab starts with empty `sessionStorage` (the print view, a middle-click), so on load an admin tab without a key asks this origin's other admin tabs for it over a `BroadcastChannel` and waits up to 300 ms before showing sign-in. "Sign out" removes it from every admin tab, and so does any `401`, which also returns to sign-in.
- Admin pages are a separate lazy chunk with `noindex`, so customers never download them. Customer pages have no link to `/admin`.
- Add `ADMIN_LOGIN_KEY` to `server/.env.example`, `.env.example` and `docker-compose.yml`, with its minimum length.

**Acceptance criteria**

- [x] AC5.1 Without `ADMIN_LOGIN_KEY` configured, admin routes return `404` and customer routes are unaffected.
- [x] AC5.2 A missing or wrong login key returns `401`; the right one succeeds.
- [x] AC5.3 No log line contains the login key or the `Authorization` header.
- [x] AC5.4 The home page does not download the admin chunk.
- [x] AC5.5 After a `401`, the admin is back at sign-in with the login key removed.

### A2 — Create an event with ticket categories

**`POST /api/admin/events`**

```json
{
  "id": "0b8d9c44-2f61-4c3e-a7a5-8f1d2e3c4b5a",
  "name": "Aurora Nights World Tour",
  "venue": "Madison Square Garden, New York",
  "startsAtLocal": "2027-03-14T20:00",
  "timeZone": "America/New_York",
  "categories": [
    { "name": "VIP", "quantity": 200, "priceCents": 15000 },
    { "name": "Floor Standing", "quantity": 2000, "priceCents": 8950 },
    { "name": "Balcony", "quantity": 1500, "priceCents": 4500 }
  ]
}
```

**Response (`201`, or `200` for a repeat):** `{ "event": … }` in the `GET /api/admin/events/{id}` shape.

**Rules**

- `id` is a UUID generated by the client once per form. A repeat with the same `id` and identical content returns `200` with the stored event; different content is `409 EVENT_EXISTS`. A double click therefore cannot create two events.
- `name` and `venue`: trimmed, 1–200 characters.
- `startsAtLocal` is the wall-clock time at the venue (`YYYY-MM-DDTHH:MM`), and `timeZone` an IANA name. The server converts them to an instant with `time.LoadLocation`; embed `time/tzdata` so the container does not need a zone database. A time skipped by a daylight-saving change is `400`; a repeated one takes the earlier instant. The instant must be in the future and at most two years ahead.
- `categories`: 1–10 entries.
  - `name`: trimmed, 1–40 characters, unique within the event ignoring case.
  - `quantity`: 1–100,000.
  - `priceCents`: 1–1,000,000 ($0.01–$10,000.00). Money stays integer cents in the API.
- The server derives each category's code from its name: uppercase, runs of non-alphanumeric characters become `_`, trimmed of `_`, at most 32 characters. An empty result becomes `CATEGORY`; a code already used in the event gets `_2`, `_3`, …. Codes are what bookings send as `tier`.
- The event and all its inventory rows (`available_quantity = total_quantity`) are inserted in one transaction.
- Any rule broken is `400 INVALID_REQUEST`, with a message naming the field.

**Form**

- Fields: name, venue, date and time, time zone (a `<select>` of `Intl.supportedValuesOf('timeZone')`, defaulting to the browser's), and a category table with Add and Remove rows (at least one).
- Price is entered in dollars (`$` prefix, e.g. `89.50`) and converted to cents by string parsing, never through floating point: `^\d{1,5}(\.\d{1,2})?$`.
- The form shows the capacity and the gross value at full sale.
- On success it goes to `/admin/events/:eventId`. On a network error, timeout or `5xx` it offers a retry with the same `id`.

**Acceptance criteria**

- [x] AC2.1 An admin can create an event with three named categories, and it appears in the public catalog within the list's cache time (15 s).
- [x] AC2.2 A customer can book several of its categories in one booking; prices come from the stored inventory.
- [x] AC2.3 `$89.50` is stored as `8950` cents; `89.505`, `-1`, `0` and `abc` are rejected in the form and by the API.
- [x] AC2.4 Submitting twice with the same `id` creates one event.
- [x] AC2.5 `20:00` in `America/New_York` is stored as `01:00Z` the next day in winter and `00:00Z` in summer; `02:30` on the spring-forward date is rejected.
- [x] AC2.6 Duplicate category names, 0 or 11 categories, and a past date are each rejected with `400` and nothing is written.

### A1 — Event dashboard

**`GET /api/admin/events`** — `limit` (default 20, max 50), `cursor`, `q` (name substring, as spec 02 F5).

```json
{
  "events": [{
    "id": "…", "name": "…", "venue": "…", "startsAt": "…", "timeZone": "America/New_York",
    "capacity": 3700, "sold": 412,
    "confirmedBookings": 97, "failedBookings": 6,
    "revenueCents": 3954300
  }],
  "nextCursor": "opaque-or-null"
}
```

- All events, past included, ordered by `(starts_at DESC, id DESC)` so the latest are first.
- `sold` is `total_quantity - available_quantity` summed; `revenueCents` is the sum of `total_price_cents` of confirmed bookings. Figures are aggregated for the page's events only.

**`GET /api/admin/events/{id}`** adds `categories: [{ tier, displayName, priceCents, totalQuantity, availableQuantity, sold, revenueCents }]`. Unknown ID is `404 EVENT_NOT_FOUND`.

**Page**

- `/admin`: a table of events — name, venue, date in the event's time zone, a sold / capacity bar, bookings, revenue — with name search, Next / Previous, and a "New event" button.
- `/admin/events/:eventId`: the event's details, one row per category (price, sold, remaining, revenue), and below it the bookings list (A3) filtered to this event.

**Acceptance criteria**

- [x] AC1.1 The dashboard shows every event, including past and sold-out ones, latest first.
- [x] AC1.2 After a booking, sold, bookings and revenue match the database on reload.
- [x] AC1.3 Per-category sold plus remaining equals the category's total.
- [ ] AC1.4 Loading, empty and error-with-retry states are shown.

### A3 — Bookings list, search and print

**`POST /api/admin/bookings/search`** — a `POST` so the email stays out of URLs and access logs (D4).

```json
{ "eventId": "…or omitted", "query": "fan@exa", "status": "confirmed", "limit": 20, "cursor": null }
```

```json
{
  "bookings": [{
    "id": "…", "eventId": "…", "eventName": "…", "startsAt": "…",
    "email": "fan@example.com",
    "items": [{ "tier": "VIP", "displayName": "VIP", "quantity": 2, "unitPriceCents": 15000, "lineTotalCents": 30000 }],
    "ticketCount": 2,
    "totalPriceCents": 30000,
    "status": "confirmed",
    "createdAt": "…"
  }],
  "nextCursor": "opaque-or-null"
}
```

**Rules**

- Ordered by `(created_at DESC, id DESC)`, newest first; keyset cursor over those two columns. `limit` default 20, max 100. A cursor belongs to one set of filters.
- `status`: `confirmed`, `payment_failed` or omitted for both. `eventId` must be a UUID.
- `query` is trimmed, at most 254 characters. Empty means no filter. Otherwise a booking matches if any of these holds:
  - `query` is a full UUID equal to the booking ID;
  - `query`, with hyphens removed, is 4–32 hex characters and the ID starts with it (a range on the primary key, not a text scan);
  - `query` has at least 3 characters and is a case-insensitive substring of `customer_email` (`%` and `_` literal).
  A non-empty query that can satisfy none of these is `400 INVALID_REQUEST`. The message never repeats the query.
- `email` is `null` for bookings made before spec 02.
- **`GET /api/admin/bookings/{id}`** returns `{ "booking": … }` in the same shape, plus the event's `venue` and `timeZone`. Unknown or malformed ID is `404 BOOKING_NOT_FOUND`.

**Page**

- Columns: booking ID (first 8 characters, full ID on hover and a copy button), event (on `/admin/bookings` only), email, tickets ("2 × VIP, 3 × Balcony"), total, status, created time, and a **Print** action.
- One search box labelled "Booking ID or email" and a status filter. Input is debounced (300 ms) and a late response never replaces a newer one. Search terms are **not** put in the URL or `localStorage`.
- Next / Previous: the client keeps the stack of cursors it has used. Page size 20 or 50. The range shown is stated ("Bookings 21–40").
- **Print** opens `/admin/bookings/:id/print` in a new tab, so the list keeps its place. It is disabled for `payment_failed` bookings, with the reason as its accessible description.

**Acceptance criteria**

- [x] AC3.1 The list shows 20 bookings per page; Next and Previous page through all bookings with none repeated or skipped, while new bookings arrive.
- [x] AC3.2 Pasting a full booking ID shows exactly that booking; its first 8 characters show it among any others sharing that start.
- [x] AC3.3 Part of an email, in any case, shows that customer's bookings.
- [x] AC3.4 On an event's page, only that event's bookings appear.
- [x] AC3.5 No URL, server log line or error response contains a searched email (checked by a test, like spec 02 AC7.6).
- [x] AC3.6 Print is available for confirmed bookings only.
- [ ] AC3.7 With 10,000 bookings, `EXPLAIN` shows index use for the unfiltered list, a deep cursor page, ID prefix search and email search.

### A4 — Printed ticket

The print page renders one ticket per admission and a **Print** button that calls `window.print()`. It is plain HTML and CSS with `@media print`; no PDF library.

```
┌──────────────────────────────────────────────────────┬┄┬──────────────────┐
│ ADMIT ONE                                  VIP       │┆│ ADMIT ONE        │
│                                                      │┆│                  │
│ AURORA NIGHTS WORLD TOUR                             │┆│ Aurora Nights    │
│ Madison Square Garden, New York                      │┆│ World Tour       │
│ SUN 14 MAR 2027 · 8:00 PM EDT                        │┆│ 14 Mar 2027      │
│                                                      │┆│ 8:00 PM EDT      │
│ Category  VIP · No assigned seat     Price  $150.00  │┆│ VIP              │
│ Ticket    3 of 8                                     │┆│ 3 of 8           │
│ Ticket no. 4B7F6C1E-03                               │┆│ 4B7F6C1E-03      │
│ Booking 4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10         │┆│                  │
│ Valid for one admission. Not for resale.             │┆│                  │
└──────────────────────────────────────────────────────┴┄┴──────────────────┘
         main body (4 in / 102 mm)                         stub (1.5 in / 38 mm)
```

**Content**

| Field | Main body | Stub |
|-------|:---------:|:----:|
| "ADMIT ONE" | ✓ | ✓ |
| Event name | ✓ (largest text) | ✓ (wrapped, 2 lines max) |
| Venue | ✓ | |
| Date and time, with zone abbreviation, in the event's time zone | ✓ | ✓ |
| Category, and "No assigned seat" | ✓ | category |
| Unit price in USD | ✓ | |
| "Ticket *n* of *N*" for the booking | ✓ | ✓ |
| Ticket number | ✓ | ✓ |
| Full booking ID | ✓ | |
| Conditions line | ✓ | |

- **Ticket number**: the first 8 characters of the booking ID in uppercase, a hyphen, and the two-digit admission number (`4B7F6C1E-03`). Admissions are numbered from 1 in the order of the booking's lines (highest price first, then code), so a reprint is identical. The short form can repeat across bookings; the full booking ID printed beside it is the authority.
- **No personal data on the ticket**: the email is not printed.
- **Size and layout**: each ticket is 5.5 × 2 in with a 1.5 in stub behind a dashed perforation line, inside a thin solid cut border. `@page { margin: 0.5in }`; tickets are stacked with 0.25 in gaps and `break-inside: avoid`, four to a Letter or A4 page.
- **Print-safe**: black text and borders on white, legible in greyscale, with no meaning carried by colour or background. A coloured category band may use `print-color-adjust: exact`, but the ticket must read the same if the browser drops it. Sizes in `in`/`pt`, not `px`; event name 16 pt, body 9 pt, minimum 7 pt. IDs in a monospace font.
- On screen the page shows the tickets at actual size, the Print button and a "Back to bookings" link; `@media print` hides everything but the tickets.
- A `payment_failed` or unknown booking shows a message instead of tickets.

**Acceptance criteria**

- [x] AC4.1 A booking of 5 VIP + 3 Balcony prints 8 tickets numbered 1–8, VIP first.
- [ ] AC4.2 Printing to PDF on Letter and on A4 gives 4 tickets per page with none split across pages (checked in Chrome and Firefox).
- [x] AC4.3 The printed time is the event's local time with its zone, whatever the admin's time zone.
- [ ] AC4.4 The printout contains no email address and no navigation or buttons.
- [x] AC4.5 Printing twice produces identical tickets.
- [ ] AC4.6 Printed in greyscale with backgrounds off, every field is still readable.

## 4. Changes to existing behaviour

Free-form categories (D2) touch the booking path. These changes are deliberate:

| Area | Before | After |
|------|--------|-------|
| `ticket_inventory.tier` | `CHECK (tier IN ('VIP','FRONT_ROW','GA'))` | `CHECK (tier ~ '^[A-Z0-9_]{1,32}$')`, plus a `display_name` column |
| Booking `items` | 1–3 entries, codes from `tier.All` | 1–10 distinct codes of the right format; the sum stays at most 10. Row locks per booking rise from 3 to at most 10 |
| Unknown code for the event | `400` "tier must be one of VIP, FRONT_ROW or GA." | Rejected by the existing "no tickets for this tier" error when the locked rows are fewer than requested. Update `contract.golden` for this intended change |
| Display names | `tier.DisplayName(code)` | `ticket_inventory.display_name`, in the catalog, the `409` message and the confirmation email |
| Line order (`Request.Lines`) | By fixed tier price | Known codes by their fixed price as today, then other codes alphabetically. Existing request hashes do not change |
| `TierCode` in `app/src/api/types.ts` | `'VIP' \| 'FRONT_ROW' \| 'GA'` | `string`; the booking page already lists the tiers the API returns |
| `tier` package | The list of all tiers | Reference data for the seed and legacy ordering only |

Everything in the CLAUDE.md invariants still holds: one transaction, one `ORDER BY tier … FOR UPDATE` query, totals from `ticket_inventory.price_cents`, the same replay and hashing rules. "Changing tiers" in CLAUDE.md's conventions is replaced by "categories are data".

## 5. Data model

New migration `0007_admin.sql`:

```sql
ALTER TABLE events
    ADD COLUMN time_zone  text        NOT NULL DEFAULT 'UTC',
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();

ALTER TABLE ticket_inventory DROP CONSTRAINT ticket_inventory_tier_check;
ALTER TABLE ticket_inventory
    ADD CONSTRAINT ticket_inventory_tier_format CHECK (tier ~ '^[A-Z0-9_]{1,32}$'),
    ADD COLUMN display_name text;
UPDATE ticket_inventory SET display_name = CASE tier
    WHEN 'VIP' THEN 'VIP' WHEN 'FRONT_ROW' THEN 'Front Row' WHEN 'GA' THEN 'General Admission' END;
ALTER TABLE ticket_inventory ALTER COLUMN display_name SET NOT NULL;

CREATE INDEX bookings_created_idx       ON bookings (created_at DESC, id DESC);
CREATE INDEX bookings_event_created_idx ON bookings (event_id, created_at DESC, id DESC);
CREATE INDEX bookings_email_trgm_idx    ON bookings USING gin (lower(customer_email) gin_trgm_ops);
```

Confirm the generated constraint name before writing the migration. Event and inventory rows created by the admin also store `display_name`; the existing seed migrations are not edited.

## 6. Backend structure

Follows spec 03; no new domain package.

| Package | Adds |
|---------|------|
| `event` | `Create` in service and repository (event + inventory in one transaction, idempotent on `id`); admin list and detail with figures; validation in a new `validate.go`. Reads `bookings` for revenue, the counterpart of `booking` reading `events` |
| `booking` | `Search` and `GetByID` in service and repository; the `Lines` order and format checks of §4 |
| `notification` | Reads `display_name` instead of using `tier` |
| `httpapi` | `Deps.AdminLoginKey` and `Deps.AdminControllers`, registered behind a `requireAdmin` middleware on `/api/admin/`; CORS for `Authorization` |
| `config` | `ADMIN_LOGIN_KEY` |
| `cmd/api` | Wiring, and Swagger comments with a bearer security definition (`go generate ./cmd/api`) |

Admin routes use the generic `Create`, `Get` and `GetBy` handlers with a `no-store` response writer. `booking` and `event` still never import each other, and `service.go` / `data.go` still import neither `net/http` nor `pgx`.

Frontend: `app/src/admin/` holds the admin pages, hooks and an `adminClient.ts` that adds the bearer header, and turns a `401` into sign-out. `matchRoute` gains the admin routes; `App.tsx` loads the admin chunk with `React.lazy`. No UI or print library.

## 7. Testing

- Unit: category code derivation and collisions, dollar parsing, local time and DST conversion, search query classification and UUID prefix ranges, ticket numbering and ordering, `Lines` order and unchanged hashes for known codes.
- Controller: `401` / `404` for the login key cases, `no-store` on every admin response.
- Integration (`TEST_DATABASE_URL`, `testdb.NewFixture`): create-event idempotency, figures after confirmed and failed bookings, keyset paging with concurrent inserts, each search form, booking a custom category, and the concurrency test re-run on an event with 10 custom categories (no deadlock, no oversell).
- Contract: add the admin routes to `contract.golden` and regenerate it with `-update` for these intended changes only.
- Privacy: a test searches by a known email and finds it in no log line, URL or error body.
- Frontend (Vitest): routing and sign-out on `401`, the create form's validation and conversions, search debounce and stale responses, cursor stack, and the print view (ticket count, numbering, no email, time zone).
- Manual: AC4.2 and AC4.6 in Chrome and Firefox print preview.

## 8. Delivery order

| Phase | Contents | Done when |
|-------|----------|-----------|
| 1 | Migration, free-form categories in the booking path, display names (§4, §5) | Existing tests pass, contract change reviewed, hashes unchanged |
| 2 | Admin login key middleware and config (A5) | AC5.1–AC5.3 |
| 3 | Create event API and form (A2) | AC2.x |
| 4 | Dashboard and event detail (A1) | AC1.x |
| 5 | Bookings search API and list (A3) | AC3.x |
| 6 | Print page (A4) | AC4.x |
| 7 | README (admin setup, API, ticket design), CLAUDE.md layout, invariants and conventions, Swagger | Docs match the code |

Integration tests need `TEST_DATABASE_URL`; without it they are skipped and do not count as passing.
